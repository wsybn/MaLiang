package assets

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A distinct transport per trusted origin prevents reusing a private connection
// for a request evaluated under a different origin's policy.
type snapshotTransport struct {
	public  *http.Transport
	trusted map[string]*http.Transport
}

// SnapshotOrigin normalizes the scheme, hostname and port of an image URL.
func SnapshotOrigin(u *url.URL) (string, error) {
	if err := validURL(u); err != nil {
		return "", err
	}
	host := strings.ToLower(u.Hostname())
	if strings.ContainsAny(host, "*%") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid image host")
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", errors.New("invalid image port")
	}
	return u.Scheme + "://" + net.JoinHostPort(host, strconv.Itoa(n)), nil
}
func SnapshotClient(configured string) (*http.Client, error) {
	t := &snapshotTransport{public: assetTransport(false, false), trusted: map[string]*http.Transport{}}
	for _, value := range strings.Split(configured, ",") {
		raw := strings.TrimSpace(value)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
			return nil, errors.New("SNAPSHOT_TRUSTED_IMAGE_ORIGINS requires HTTP(S) origins")
		}
		key, err := SnapshotOrigin(u)
		if err != nil {
			return nil, errors.New("invalid origin in SNAPSHOT_TRUSTED_IMAGE_ORIGINS")
		}
		ip, _ := netip.ParseAddr(u.Hostname())
		t.trusted[key] = assetTransport(true, ip.Unmap().IsLoopback() || strings.EqualFold(u.Hostname(), "localhost"))
	}
	return assetClient(t, 15*time.Second), nil
}
func (t *snapshotTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	key, err := SnapshotOrigin(r.URL)
	if err != nil {
		return nil, err
	}
	transport := t.public
	if allowed := t.trusted[key]; allowed != nil {
		transport = allowed
	}
	return transport.RoundTrip(r)
}
func (t *snapshotTransport) CloseIdleConnections() {
	t.public.CloseIdleConnections()
	for _, v := range t.trusted {
		v.CloseIdleConnections()
	}
}
