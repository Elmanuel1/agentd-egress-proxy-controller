package agentd

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

const session = "sesn_01ABCDEFGHIJKLMNOPQRSTUV"

type results struct{ got []string }

func (r *results) AgentdCall(_ context.Context, result string, _ time.Duration) {
	r.got = append(r.got, result)
}

// client trusts only the test server's certificate.
func client(srv *httptest.Server, timeout time.Duration, rec Recorder) *Client {
	base, _ := url.Parse(srv.URL)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return NewClient(base, roots, timeout, rec)
}

func TestVaults(t *testing.T) {
	var redirected atomic.Bool
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    []string
		wantErr error
		result  string
	}{
		{name: "200", want: []string{"vlt_1", "vlt_2"}, result: "ok",
			handler: answer(200, `{"id":"`+session+`","vault_ids":["vlt_1","vlt_2"]}`)},
		{name: "200 with no vaults", want: []string{}, result: "ok", handler: answer(200, `{"vault_ids":[]}`)},
		{name: "401", wantErr: ErrRefused, result: "refused", handler: answer(401, `{}`)},
		{name: "403", wantErr: ErrRefused, result: "refused", handler: answer(403, `{}`)},
		{name: "404", wantErr: ErrRefused, result: "refused", handler: answer(404, `{}`)},
		{name: "500", wantErr: errAny, result: "error", handler: answer(500, `{}`)},
		{name: "no vault_ids", wantErr: errAny, result: "error", handler: answer(200, `{"id":"x"}`)},
		{name: "not JSON", wantErr: errAny, result: "error", handler: answer(200, `<html>`)},
		{name: "redirect not followed", wantErr: errAny, result: "error", handler: func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/elsewhere" {
				redirected.Store(true)
				return
			}
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}},
		{name: "timeout", wantErr: errAny, result: "error", handler: func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := make(chan *http.Request, 1)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case requests <- r.Clone(context.Background()):
				default:
				}
				tt.handler(w, r)
			}))
			defer srv.Close()
			rec := &results{}
			got, err := client(srv, 200*time.Millisecond, rec).Vaults(context.Background(), session, "work-token")
			var seen *http.Request
			select {
			case seen = <-requests:
			case <-time.After(5 * time.Second):
				t.Fatal("agentd saw no request")
			}
			switch {
			case errors.Is(tt.wantErr, errAny) && err == nil, !errors.Is(tt.wantErr, errAny) && !errors.Is(err, tt.wantErr):
				t.Fatalf("Vaults() error = %v, want %v", err, tt.wantErr)
			case !slices.Equal(got, tt.want):
				t.Errorf("Vaults() = %v, want %v", got, tt.want)
			case !slices.Equal(rec.got, []string{tt.result}):
				t.Errorf("recorded %v, want [%s]", rec.got, tt.result)
			case seen.Method != http.MethodGet || seen.URL.Path != "/v1/sessions/"+session:
				t.Errorf("request %s %s, want GET /v1/sessions/%s", seen.Method, seen.URL.Path, session)
			case seen.Header.Get("Authorization") != "Bearer work-token":
				t.Errorf("Authorization = %q, want the work token", seen.Header.Get("Authorization"))
			case seen.Header.Get("anthropic-beta") != betaHeader:
				t.Errorf("anthropic-beta = %q", seen.Header.Get("anthropic-beta"))
			case redirected.Load():
				t.Error("the client followed a redirect")
			}
		})
	}
}

var errAny = errors.New("any error")

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestClientTrustsOnlyItsRoots(t *testing.T) {
	srv := httptest.NewTLSServer(answer(200, `{"vault_ids":[]}`))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	rec := &results{}
	_, err := NewClient(base, x509.NewCertPool(), time.Second, rec).Vaults(context.Background(), session, "tok")
	if err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("Vaults() error = %v, want a TLS failure against a server signed by another CA", err)
	}
	if !slices.Equal(rec.got, []string{"error"}) {
		t.Errorf("recorded %v, want [error]", rec.got)
	}
}
