package assets

import (
	"net/netip"
	"testing"
)

func TestSnapshotOriginValidation(t *testing.T) {
	for _, invalid := range []string{"*", "https://*.internal", "https://img.internal/private", "https://user:secret@img.internal", "https://img.internal?token=test", "https://img.internal:0", "file:///local-assets"} {
		if _, err := SnapshotClient(invalid); err == nil {
			t.Errorf("accepted invalid snapshot origin")
		}
	}
	for _, ip := range []string{"10.2.3.4", "127.0.0.1", "::ffff:127.0.0.1", "fd00::1", "fe80::1", "169.254.169.254", "100.64.0.1", "2002:a00:1::1"} {
		if publicIP(netip.MustParseAddr(ip)) {
			t.Errorf("%s unexpectedly public", ip)
		}
	}
}
