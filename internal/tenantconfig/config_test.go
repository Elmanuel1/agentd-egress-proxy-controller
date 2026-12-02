package tenantconfig

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, f fixture, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, post(proxyKey, f.token(t, session, pair, 2*time.Hour), "[::ffff:"+proxyPod+"]:5000", body))
	var fields map[string]json.RawMessage
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &fields); err != nil {
			t.Fatalf("body %q: %v", w.Body, err)
		}
	}
	return w.Code, fields
}

func TestTenantConfigServesTheTokensCredentials(t *testing.T) {
	f := newFixture(t)
	status, fields := serve(t, f, `{"config_hash":""}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !slices.Equal(f.creds.asked, []string{"vlt_1", "vlt_2"}) {
		t.Errorf("asked for vaults %v, want the token's [vlt_1 vlt_2]", f.creds.asked)
	}
	want := map[string]string{ //nolint:gosec // G101: expected JSON, not credentials.
		"rules":      "null",
		"transforms": "null",
		// Sorted by id; archived, foreign-workspace, other-type and other-vault credentials left out.
		"secrets": `[{"id":"cred_a"},{"id":"cred_c"}]`,
	}
	for key, value := range want {
		if string(fields[key]) != value {
			t.Errorf("%s = %s, want %s", key, fields[key], value)
		}
	}
	var hash string
	if err := json.Unmarshal(fields["config_hash"], &hash); err != nil || !strings.HasPrefix(hash, "sha256:") || len(hash) != 71 {
		t.Errorf("config_hash = %s, want sha256:<64 hex>", fields["config_hash"])
	}
	if !slices.Equal(*f.rec, outcomes{"served"}) {
		t.Errorf("outcomes = %v", *f.rec)
	}
}

func TestTenantConfigHashOnly(t *testing.T) {
	f := newFixture(t)
	_, first := serve(t, f, `{"config_hash":""}`)
	var hash string
	if err := json.Unmarshal(first["config_hash"], &hash); err != nil {
		t.Fatal(err)
	}

	status, fields := serve(t, f, `{"config_hash":"`+hash+`"}`)
	if status != http.StatusOK || len(fields) != 1 || string(fields["config_hash"]) != `"`+hash+`"` {
		t.Errorf("matching hash: status %d, body %v, want 200 with config_hash only", status, fields)
	}

	_, fields = serve(t, f, `{"config_hash":"sha256:stale"}`)
	if _, full := fields["secrets"]; !full {
		t.Errorf("stale hash: body %v, want the full config", fields)
	}
	if !slices.Equal(*f.rec, outcomes{"served", "unchanged", "served"}) {
		t.Errorf("outcomes = %v", *f.rec)
	}
}

func TestTenantConfigEqualSetsShareOneConfig(t *testing.T) {
	a, _ := build(pair, []string{"vlt_1"}, []Credential{cred("cred_b", "vlt_1", "wrkspc_1", EnvironmentVariable, false),
		cred("cred_a", "vlt_1", "wrkspc_1", EnvironmentVariable, false)})
	b, _ := build(pair, []string{"vlt_1"}, []Credential{cred("cred_a", "vlt_1", "wrkspc_1", EnvironmentVariable, false),
		cred("cred_b", "vlt_1", "wrkspc_1", EnvironmentVariable, false)})
	if a.ConfigHash != b.ConfigHash {
		t.Error("the same credentials in another order give another config")
	}
	empty, _ := build(pair, []string{"vlt_1"}, nil)
	if body, _ := json.Marshal(empty); !strings.Contains(string(body), `"secrets":[]`) {
		t.Errorf("no credentials: body %s, want an empty secrets array", body)
	}
}
