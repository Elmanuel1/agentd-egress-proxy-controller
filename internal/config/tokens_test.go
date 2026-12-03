package config

import (
	"crypto/x509"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const seed = "0101010101010101010101010101010101010101010101010101010101010101"

func withRegion(values map[string]string) func(string) string {
	values[EnvAWSRegion] = "ca-central-1"
	return env(values)
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func caFile(t *testing.T) (string, []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	return writeFile(t, "ca.crt", data), data
}

func TestTokensFromEnv(t *testing.T) {
	path, data := caFile(t)
	cfg, err := FromEnv(withRegion(map[string]string{
		EnvTokenKeys:       "k2:" + seed + ",k1:" + seed,
		EnvAgentdURL:       "https://agentd.agentd.svc:8443",
		EnvAgentdCAFile:    path,
		EnvSessionTokenTTL: "30m",
	}))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	want := x509.NewCertPool()
	want.AppendCertsFromPEM(data)
	if !slices.Equal(cfg.Tokens.Keys.IDs(), []string{"k2", "k1"}) || cfg.Tokens.TTL != 30*time.Minute ||
		cfg.Tokens.AgentdURL.String() != "https://agentd.agentd.svc:8443" || !cfg.Tokens.AgentdCAs.Equal(want) {
		t.Errorf("Tokens = %+v", cfg.Tokens)
	}
}

func TestTokensFromEnvRefusals(t *testing.T) {
	ca, _ := caFile(t)
	notPEM := writeFile(t, "ca.txt", []byte("not a certificate"))
	keys := func(extra map[string]string) map[string]string {
		values := map[string]string{EnvTokenKeys: "k1:" + seed, EnvAgentdURL: "https://agentd", EnvAgentdCAFile: ca}
		for k, v := range extra {
			values[k] = v
		}
		return values
	}
	tests := []struct {
		name     string
		env      map[string]string
		variable string
	}{
		{name: "malformed key entry", variable: EnvTokenKeys, env: keys(map[string]string{EnvTokenKeys: "k1" + seed})},
		{name: "short seed", variable: EnvTokenKeys, env: keys(map[string]string{EnvTokenKeys: "k1:" + seed[:40]})},
		{name: "no agentd URL", variable: EnvAgentdURL, env: keys(map[string]string{EnvAgentdURL: ""})},
		{name: "plain http agentd URL", variable: EnvAgentdURL, env: keys(map[string]string{EnvAgentdURL: "http://agentd.agentd.svc"})},
		{name: "agentd URL that does not parse", variable: EnvAgentdURL, env: keys(map[string]string{EnvAgentdURL: "https://["})},
		{name: "agentd URL with userinfo", variable: EnvAgentdURL,
			env: keys(map[string]string{EnvAgentdURL: "https://user:pass@agentd"})}, //nolint:gosec // G101: a refused test URL, not a credential.
		{name: "agentd URL with no host", variable: EnvAgentdURL, env: keys(map[string]string{EnvAgentdURL: "https:///v1"})},
		{name: "no agentd CA file", variable: EnvAgentdCAFile, env: keys(map[string]string{EnvAgentdCAFile: ""})},
		{name: "missing agentd CA file", variable: EnvAgentdCAFile, env: keys(map[string]string{EnvAgentdCAFile: ca + ".missing"})},
		{name: "agentd CA file with no certificate", variable: EnvAgentdCAFile, env: keys(map[string]string{EnvAgentdCAFile: notPEM})},
		{name: "ttl not a duration", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "1 hour"}},
		{name: "ttl over 24 h", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "25h"}},
		{name: "ttl under a minute", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "30s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromEnv(withRegion(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.variable) {
				t.Fatalf("FromEnv() error = %v, want one naming %s", err, tt.variable)
			}
			if strings.Contains(err.Error(), seed[:16]) || strings.Contains(err.Error(), "pass") {
				t.Errorf("error %q quotes a secret", err)
			}
		})
	}
}
