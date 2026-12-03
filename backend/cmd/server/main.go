package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"screenshot-to-code/backend/internal/config"
	"screenshot-to-code/backend/internal/httpapi"
	"screenshot-to-code/backend/internal/preview"
	"screenshot-to-code/backend/internal/storage"
)

func listen(host string, port, attempts int) (net.Listener, error) {
	if port < 0 || port > 65535 || attempts < 1 {
		return nil, fmt.Errorf("invalid port or maximum number of attempts")
	}
	// A watcher gives all of its children one private file. Only the first
	// successful bind selects a port, including an OS-assigned port for --port 0.
	addrFile := os.Getenv("STC_DEV_LISTEN_ADDR_FILE")
	if addrFile != "" {
		addr, err := os.ReadFile(addrFile)
		if err == nil {
			return net.Listen("tcp", string(addr))
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	for offset := 0; offset < attempts && port+offset <= 65535; offset++ {
		listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port+offset)))
		if err == nil {
			if addrFile != "" {
				tmp := addrFile + ".tmp"
				err = os.WriteFile(tmp, []byte(listener.Addr().String()), 0600)
				if err == nil {
					err = os.Rename(tmp, addrFile)
				}
				if err != nil {
					listener.Close()
					return nil, err
				}
			}
			return listener, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("No available port found from %d to %d", port, min(65535, port+attempts-1))
}

func main() {
	host := flag.String("host", "127.0.0.1", "address to listen on")
	port := flag.Int("port", 7001, "first port to listen on")
	attempts := flag.Int("max-port-attempts", 1, "number of consecutive ports to try")
	flag.Parse()
	cfg, err := config.Load(".")
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(cfg.Assets, 0755); err != nil {
		log.Fatal(err)
	}
	db, err := storage.Open(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	listener, err := listen(*host, *port, *attempts)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Listening on %s (debug=%t)", listener.Addr(), cfg.Debug)
	browser := &preview.Chromium{}
	defer browser.Close()
	browser.Available()
	if err := serve(listener, httpapi.NewMux(db, browser)); err != nil {
		log.Fatal(err)
	}
}

func serve(listener net.Listener, mux *httpapi.Mux) error {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	server := http.Server{Handler: httpapi.CORS(mux), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		return err
	case <-signals:
	}
	mux.BeginShutdown()
	drained := make(chan error, 1)
	go func() {
		err := server.Shutdown(context.Background())
		if serveErr := <-served; err == nil && !errors.Is(serveErr, http.ErrServerClosed) {
			err = serveErr
		}
		mux.WaitGenerations()
		drained <- err
	}()
	select {
	case <-signals:
		mux.CancelGenerations()
		return <-drained
	case err := <-drained:
		return err
	}
}
