package sessiontokens

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/agentd"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

const (
	session   = "sesn_01ABCDEFGHIJKLMNOPQRSTUV"
	other     = "sesn_01ZZZZZZZZZZZZZZZZZZZZZZ"
	noPod     = "sesn_01NOPODNOPODNOPODNOPODX"
	podIP     = "10.0.3.7"
	workToken = "work-token-1"
)

var (
	pair = model.Pair{WorkspaceID: "wrkspc_1", EnvironmentID: "env_1"}
	now  = time.Unix(1_800_000_000, 0)
)

type sandboxes map[string]model.Sandbox

func (s sandboxes) SandboxOf(id string) (model.Sandbox, bool) {
	sb, ok := s[id]
	return sb, ok
}

type fakeAgentd struct {
	calls int
	err   error
}

func (f *fakeAgentd) Vaults(_ context.Context, id, token string) ([]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if token != workToken {
		return nil, agentd.ErrRefused
	}
	return []string{"vlt_" + id[len(id)-1:]}, nil
}

type outcomes []string

func (o *outcomes) SessionToken(_ context.Context, outcome string) { *o = append(*o, outcome) }

func handler(t *testing.T, a agentd.Sessions, rec Recorder) *Handler {
	t.Helper()
	keys, err := tenanttoken.ParseKeyRing("k1:0101010101010101010101010101010101010101010101010101010101010101")
	if err != nil {
		t.Fatal(err)
	}
	return &Handler{
		Sandboxes: sandboxes{
			session: {Pair: pair, PodIP: netip.MustParseAddr(podIP)},
			other:   {Pair: pair, PodIP: netip.MustParseAddr("10.0.3.8")},
			noPod:   {Pair: pair},
		},
		Sessions: a, Keys: keys, TTL: time.Hour, Recorder: rec,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now },
	}
}

func request(user, pass, remote string, basic bool) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/session-tokens", nil)
	r.RemoteAddr = remote
	if basic {
		r.SetBasicAuth(user, pass)
	}
	return r
}

func TestSessionTokenRefusals(t *testing.T) {
	tests := []struct {
		name       string
		req        *http.Request
		agentdErr  error
		wantStatus int
		outcome    string
		wantCalls  int
	}{
		{name: "no Basic", req: request("", "", podIP+":4000", false), wantStatus: 401, outcome: "unauthenticated"},
		{name: "bearer instead of Basic", wantStatus: 401, outcome: "unauthenticated", req: func() *http.Request {
			r := request("", "", podIP+":4000", false)
			r.Header.Set("Authorization", "Bearer "+workToken)
			return r
		}()},
		{name: "malformed session id", req: request("sesn_1", workToken, podIP+":4000", true), wantStatus: 401, outcome: "unauthenticated"},
		{name: "empty work token", req: request(session, "", podIP+":4000", true), wantStatus: 401, outcome: "unauthenticated"},
		{name: "another pod", req: request(session, workToken, "10.0.3.9:4000", true), wantStatus: 403, outcome: "forbidden"},
		{name: "another session's pod", req: request(session, workToken, "10.0.3.8:4000", true), wantStatus: 403, outcome: "forbidden"},
		{name: "no sandbox for the session", req: request("sesn_01UNKNOWNUNKNOWNUNKNOWN", workToken, podIP+":4000", true), wantStatus: 403, outcome: "forbidden"},
		{name: "sandbox with no pod yet", req: request(noPod, workToken, podIP+":4000", true), wantStatus: 403, outcome: "forbidden"},
		{name: "agentd refuses the token", req: request(session, "stolen", podIP+":4000", true), wantStatus: 401, outcome: "refused", wantCalls: 1},
		{name: "agentd cannot answer", req: request(session, workToken, podIP+":4000", true), agentdErr: errors.New("timeout"),
			wantStatus: 503, outcome: "unavailable", wantCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &fakeAgentd{err: tt.agentdErr}
			var rec outcomes
			w := httptest.NewRecorder()
			handler(t, a, &rec).ServeHTTP(w, tt.req)
			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if !slices.Equal(rec, outcomes{tt.outcome}) {
				t.Errorf("outcomes = %v, want [%s]", rec, tt.outcome)
			}
			if a.calls != tt.wantCalls {
				t.Errorf("agentd calls = %d, want %d", a.calls, tt.wantCalls)
			}
			if got := w.Header().Get("WWW-Authenticate"); (tt.wantStatus == 401) != (got != "") {
				t.Errorf("WWW-Authenticate = %q on a %d", got, w.Code)
			}
		})
	}
}

func TestSessionTokenIssued(t *testing.T) {
	a := &fakeAgentd{}
	var rec outcomes
	h := handler(t, agentd.NewCache(a, func() time.Time { return now }), &rec)
	for _, remote := range []string{podIP + ":4000", "[::ffff:" + podIP + "]:4001"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request(session, workToken, remote, true))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
		}
		if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("headers = %v", w.Header())
		}
		var resp Response
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.TokenType != "Bearer" || resp.IssuedTokenType != issuedTokenType || resp.ExpiresIn != 3600 {
			t.Errorf("response = %+v", resp)
		}
		claims, err := h.Keys.Verify(resp.AccessToken, "wrkspc_1/env_1", now)
		if err != nil {
			t.Fatalf("token does not verify: %v", err)
		}
		if claims.Subject != session || !slices.Equal(claims.Vaults, []string{"vlt_V"}) || claims.ExpiresAt != now.Add(time.Hour).Unix() {
			t.Errorf("claims = %+v", claims)
		}
	}
	if a.calls != 1 {
		t.Errorf("agentd calls = %d, want 1 (the second request is a cache hit)", a.calls)
	}
	if !slices.Equal(rec, outcomes{"issued", "issued"}) {
		t.Errorf("outcomes = %v", rec)
	}
}
