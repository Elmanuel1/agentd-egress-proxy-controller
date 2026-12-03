package tenantconfig

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

const (
	session   = "sesn_01ABCDEFGHIJKLMNOPQRSTUV"
	deleted   = "sesn_01DELETEDDELETEDDELETED"
	elsewise  = "sesn_01OTHERPAIROTHERPAIROTH"
	proxyKey  = "proxy-key-pair-1"
	proxyPod  = "10.0.4.2"
	proxyKey2 = "proxy-key-pair-2"
	proxyPod2 = "10.0.4.9"
)

var (
	pair  = model.Pair{WorkspaceID: "wrkspc_1", EnvironmentID: "env_1"}
	pair2 = model.Pair{WorkspaceID: "wrkspc_1", EnvironmentID: "env_2"}
	now   = time.Unix(1_800_000_000, 0)
)

// fakeProxies knows two pairs, each with its own key and proxy pod.
type fakeProxies struct{}

func (fakeProxies) PairOfKey(d [sha256.Size]byte) (model.Pair, bool) {
	switch d {
	case sha256.Sum256([]byte(proxyKey)):
		return pair, true
	case sha256.Sum256([]byte(proxyKey2)):
		return pair2, true
	}
	return model.Pair{}, false
}

func (fakeProxies) IsProxyPod(p model.Pair, ip netip.Addr) bool {
	pods := map[model.Pair]netip.Addr{pair: netip.MustParseAddr(proxyPod), pair2: netip.MustParseAddr(proxyPod2)}
	return pods[p] == ip
}

type sandboxes map[string]model.Sandbox

func (s sandboxes) SandboxOf(id string) (model.Sandbox, bool) {
	sb, ok := s[id]
	return sb, ok
}

type fakeCredentials struct {
	err   error
	asked string
	extra []Credential
}

func cred(id, vault, typ string, archived bool) Credential {
	return Credential{ID: id, VaultID: vault, Type: typ, Archived: archived, Entry: []byte(`{"id":"` + id + `"}`)}
}

// OfWorkspace returns wrkspc_1's credentials: two that the token's vaults (vlt_1, vlt_2) select, and an
// archived one, an OAuth one and one in vault vlt_3 that they do not.
func (f *fakeCredentials) OfWorkspace(workspaceID string) ([]Credential, error) {
	f.asked = workspaceID
	return append([]Credential{
		cred("cred_c", "vlt_1", EnvironmentVariable, false),
		cred("cred_a", "vlt_2", EnvironmentVariable, false),
		cred("cred_archived", "vlt_1", EnvironmentVariable, true),
		cred("cred_oauth", "vlt_1", "mcp_oauth", false),
		cred("cred_other_vault", "vlt_3", EnvironmentVariable, false),
	}, f.extra...), f.err
}

type outcomes []string

func (o *outcomes) TenantConfig(_ context.Context, outcome string) { *o = append(*o, outcome) }

type fixture struct {
	h     *Handler
	creds *fakeCredentials
	rec   *outcomes
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	keys, err := tenanttoken.ParseKeyRing("k1:0101010101010101010101010101010101010101010101010101010101010101")
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{creds: &fakeCredentials{}, rec: &outcomes{}}
	f.h = &Handler{
		Proxies: fakeProxies{},
		Sandboxes: sandboxes{
			session:  {Pair: pair, PodIP: netip.MustParseAddr("10.0.3.7")},
			elsewise: {Pair: pair2, PodIP: netip.MustParseAddr("10.0.3.8")},
		},
		Credentials: f.creds, Keys: keys, Recorder: f.rec,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now },
	}
	return f
}

func (f fixture) token(t *testing.T, sessionID string, p model.Pair, ttl time.Duration) string {
	t.Helper()
	raw, _, err := f.h.Keys.Sign(sessionID, p, []string{"vlt_1", "vlt_2"}, now.Add(-time.Hour), ttl)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func post(key, tenant, remote, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/tenant-config", strings.NewReader(body))
	r.RemoteAddr = remote
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if tenant != "" {
		r.Header.Set(TenantTokenHeader, tenant)
	}
	return r
}

func TestTenantConfigRefusals(t *testing.T) {
	f := newFixture(t)
	good := f.token(t, session, pair, 2*time.Hour)
	parts := strings.Split(good, ".")
	tests := []struct {
		name       string
		req        *http.Request
		credErr    error
		extra      []Credential
		wantStatus int
		outcome    string
	}{
		{name: "no proxy key", req: post("", good, proxyPod+":5000", `{}`), wantStatus: 401, outcome: "proxy_refused"},
		{name: "unknown proxy key", req: post("other-key", good, proxyPod+":5000", `{}`), wantStatus: 401, outcome: "proxy_refused"},
		{name: "key from a pod that is not the pair's proxy", req: post(proxyKey, good, "10.0.3.7:5000", `{}`), wantStatus: 401, outcome: "proxy_refused"},
		{name: "pair 1's key from pair 2's proxy pod", req: post(proxyKey, good, proxyPod2+":5000", `{}`), wantStatus: 401, outcome: "proxy_refused"},
		{name: "pair 2's proxy with a pair 1 token", req: post(proxyKey2, good, proxyPod2+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "tampered signature", req: post(proxyKey, parts[0]+"."+parts[1]+"."+strings.Repeat("A", len(parts[2])), proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "no tenant token", req: post(proxyKey, "", proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "alg none", req: post(proxyKey, `eyJhbGciOiJub25lIiwia2lkIjoiazEifQ.`+parts[1]+`.`, proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "alg HS256", req: post(proxyKey, `eyJhbGciOiJIUzI1NiIsImtpZCI6ImsxIn0.`+parts[1]+`.`+parts[2], proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "token for another pair", req: post(proxyKey, f.token(t, session, pair2, 2*time.Hour), proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "expired token", req: post(proxyKey, f.token(t, session, pair, time.Hour), proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "deleted claim", req: post(proxyKey, f.token(t, deleted, pair, 2*time.Hour), proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "session whose sandbox is in another pair", req: post(proxyKey, f.token(t, elsewise, pair, 2*time.Hour), proxyPod+":5000", `{}`), wantStatus: 403, outcome: "tenant_refused"},
		{name: "body not JSON", req: post(proxyKey, good, proxyPod+":5000", `config`), wantStatus: 400, outcome: "bad_request"},
		{name: "credentials not readable", req: post(proxyKey, good, proxyPod+":5000", `{}`), credErr: errors.New("cache not synced"), wantStatus: 503, outcome: "unavailable"},
		{name: "a rendered entry that is not JSON", req: post(proxyKey, good, proxyPod+":5000", `{}`), wantStatus: 500, outcome: "error",
			extra: []Credential{{ID: "cred_bad", VaultID: "vlt_1", Type: EnvironmentVariable, Entry: []byte("{")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			*f.rec = nil
			f.creds.err, f.creds.extra = tt.credErr, tt.extra
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, tt.req)
			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if !slices.Equal(*f.rec, outcomes{tt.outcome}) {
				t.Errorf("outcomes = %v, want [%s]", *f.rec, tt.outcome)
			}
			if strings.Contains(w.Body.String(), "config_hash") {
				t.Errorf("refusal carries a config: %s", w.Body)
			}
		})
	}
}
