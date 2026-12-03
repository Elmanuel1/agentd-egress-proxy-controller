package sessiontokens

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/agentd"
)

type agentdResults struct{}

func (agentdResults) AgentdCall(context.Context, string, time.Duration) {}

// viaAgentd builds the handler on the real agentd client and its cache, against srv.
func viaAgentd(t *testing.T, srv *httptest.Server, clock *time.Time, rec Recorder) *Handler {
	t.Helper()
	base, _ := url.Parse(srv.URL)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	client := agentd.NewClient(base, roots, 300*time.Millisecond, agentdResults{})
	h := handler(t, agentd.NewCache(client, func() time.Time { return *clock }), rec)
	h.Now = func() time.Time { return *clock }
	return h
}

func TestSessionTokenThroughAgentd(t *testing.T) {
	tests := []struct {
		name       string
		agentd     http.HandlerFunc
		stopped    bool
		wantStatus int
		outcome    string
	}{
		{name: "live session", agentd: status(200, `{"vault_ids":["vlt_1"]}`), wantStatus: 200, outcome: "issued"},
		{name: "session ended (agentd 404)", agentd: status(404, `{}`), wantStatus: 401, outcome: "refused"},
		{name: "work token refused (agentd 401)", agentd: status(401, `{}`), wantStatus: 401, outcome: "refused"},
		{name: "agentd error (500)", agentd: status(500, `{}`), wantStatus: 503, outcome: "unavailable"},
		{name: "agentd redirects", wantStatus: 503, outcome: "unavailable", agentd: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/v1/sessions/"+other, http.StatusFound)
		}},
		{name: "agentd times out", wantStatus: 503, outcome: "unavailable", agentd: func(_ http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}},
		{name: "agentd unreachable", agentd: status(200, `{}`), stopped: true, wantStatus: 503, outcome: "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				tt.agentd(w, r)
			}))
			defer srv.Close()
			clock := now
			var rec outcomes
			h := viaAgentd(t, srv, &clock, &rec)
			if tt.stopped {
				srv.Close()
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, request(session, workToken, podIP+":4000", true))
			if w.Code != tt.wantStatus || !slices.Equal(rec, outcomes{tt.outcome}) {
				t.Errorf("status %d, outcomes %v; want %d, [%s]", w.Code, rec, tt.wantStatus, tt.outcome)
			}
			if tt.name == "agentd redirects" && requests.Load() != 1 {
				t.Errorf("agentd saw %d requests, want 1 (the redirect is not followed)", requests.Load())
			}
		})
	}
}

func TestSessionTokenCacheThenRefusalAfterExpiry(t *testing.T) {
	var ended atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ended.Load() {
			status(404, `{}`)(w, r)
			return
		}
		status(200, `{"vault_ids":["vlt_1"]}`)(w, r)
	}))
	defer srv.Close()
	clock := now
	var rec outcomes
	h := viaAgentd(t, srv, &clock, &rec)
	steps := []struct {
		after time.Duration
		want  int
	}{
		{0, 200},
		{agentd.CacheTTL - time.Second, 200}, // agentd says the session ended, but the answer is cached
		{time.Second, 401},                   // 60 s after the first answer, agentd is asked again
	}
	for i, s := range steps {
		clock = clock.Add(s.after)
		if i == 1 {
			ended.Store(true)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request(session, workToken, podIP+":4000", true))
		if w.Code != s.want {
			t.Errorf("step %d at +%s: status %d, want %d", i, clock.Sub(now), w.Code, s.want)
		}
	}
	if !slices.Equal(rec, outcomes{"issued", "issued", "refused"}) {
		t.Errorf("outcomes = %v", rec)
	}
}

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}
