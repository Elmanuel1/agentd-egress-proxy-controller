package endpoints

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEachServerServesOnlyItsRouteOverTLS13(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	tests := []struct {
		name  string
		srv   *http.Server
		addr  string
		path  string
		other string
	}{
		{name: "session tokens", srv: Server(SessionTokensAddr, SessionTokensRoute, ok, nil), addr: ":8443", path: "/v1/session-tokens", other: "/v1/tenant-config"},
		{name: "tenant config", srv: Server(TenantConfigAddr, TenantConfigRoute, ok, nil), addr: ":8444", path: "/v1/tenant-config", other: "/v1/session-tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.srv.Addr != tt.addr {
				t.Errorf("Addr = %q, want %q", tt.srv.Addr, tt.addr)
			}
			if tt.srv.ReadHeaderTimeout == 0 || tt.srv.ReadTimeout == 0 || tt.srv.WriteTimeout == 0 {
				t.Error("a server timeout is unset")
			}
			ts := httptest.NewUnstartedServer(tt.srv.Handler)
			ts.TLS = tt.srv.TLSConfig.Clone()
			ts.StartTLS()
			defer ts.Close()
			client := ts.Client()

			for _, c := range []struct {
				method, path string
				want         int
			}{
				{http.MethodPost, tt.path, http.StatusTeapot},
				{http.MethodGet, tt.path, http.StatusMethodNotAllowed},
				{http.MethodPost, tt.other, http.StatusNotFound},
			} {
				req, _ := http.NewRequest(c.method, ts.URL+c.path, strings.NewReader("{}"))
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("%s %s: %v", c.method, c.path, err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != c.want {
					t.Errorf("%s %s = %d, want %d", c.method, c.path, resp.StatusCode, c.want)
				}
			}

			old := client.Transport.(*http.Transport).Clone()
			old.TLSClientConfig.MaxVersion = tls.VersionTLS12
			if resp, err := (&http.Client{Transport: old}).Post(ts.URL+tt.path, "application/json", nil); err == nil {
				_ = resp.Body.Close()
				t.Error("a TLS 1.2 client connected, want TLS 1.3 only")
			}
		})
	}
}
