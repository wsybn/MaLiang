package main

import (
	"net"
	"path/filepath"
	"testing"
)

func TestDevReloadKeepsFallbackPort(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	t.Setenv("STC_DEV_LISTEN_ADDR_FILE", filepath.Join(t.TempDir(), "addr"))
	first, err := listen("127.0.0.1", port, 20)
	if err != nil {
		t.Fatal(err)
	}
	selected := first.Addr().String()
	occupied.Close()
	first.Close()
	reloaded, err := listen("127.0.0.1", port, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	if got := reloaded.Addr().String(); got != selected {
		t.Fatalf("reloaded at %s, initially served at %s", got, selected)
	}
	if other, err := listen("127.0.0.1", port, 20); err == nil {
		defer other.Close()
		t.Fatalf("occupied reload address silently changed to %s", other.Addr())
	}
}

func TestPortFallback(t *testing.T) {
	first, e := listen("127.0.0.1", 0, 1)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	port := first.Addr().(*net.TCPAddr).Port
	if l, e := listen("127.0.0.1", port, 1); e == nil {
		l.Close()
		t.Fatal("expected occupied port")
	}
	next, e := listen("127.0.0.1", port, 20)
	if e != nil {
		t.Fatal(e)
	}
	defer next.Close()
	if n := next.Addr().(*net.TCPAddr).Port; n <= port || n > port+19 {
		t.Fatal(n)
	}
}
