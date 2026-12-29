package personal

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPrivateIngress(t *testing.T) {
	for _, p := range []string{"127.0.0.1/8", "10.1.2.3/7", "192.168.1.1/8", "172.16.2.3/10", "169.254.1.2/16", "203.0.113.42/24", "fd00::1/64"} {
		if allowed(netip.MustParsePrefix(p)) {
			t.Fatalf("unexpected %s", p)
		}
	}
	p := netip.MustParsePrefix("192.168.1.10/24")
	h := ingress(p, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, c := range []struct {
		peer, path string
		want       int
	}{
		{"192.168.1.11", "readings", 204}, {"192.168.2.11", "readings", 403}, {"192.168.1.11", "usb/status", 404}, {"192.168.1.11", "settings", 404},
	} {
		r := httptest.NewRequest("POST", "https://192.168.1.10:8443/api/v1/"+c.path, nil)
		r.RemoteAddr = c.peer + ":1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s status %d", c.path, w.Code)
		}
	}
}
