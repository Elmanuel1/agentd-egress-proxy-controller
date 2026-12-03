package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/config"
)

func TestRunLogsRegions(t *testing.T) {
	var out bytes.Buffer
	getenv := func(key string) string {
		return map[string]string{config.EnvAWSRegion: "ca-central-1"}[key]
	}

	if err := run(getenv, slog.New(slog.NewJSONHandler(&out, nil))); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("log line %q is not one JSON object: %v", out.String(), err)
	}
	delete(line, "time")
	want := map[string]any{
		"level":          "INFO",
		"msg":            "controller configured",
		"aws_region":     "ca-central-1",
		"secrets_region": "ca-central-1",
	}
	if !reflect.DeepEqual(line, want) {
		t.Errorf("log line = %v, want %v", line, want)
	}
}

func TestRunRefusesMissingAWSRegion(t *testing.T) {
	var out bytes.Buffer
	getenv := func(string) string { return "" }

	err := run(getenv, slog.New(slog.NewJSONHandler(&out, nil)))

	if !errors.Is(err, config.ErrMissingAWSRegion) {
		t.Fatalf("run() error = %v, want %v", err, config.ErrMissingAWSRegion)
	}
	if out.Len() != 0 {
		t.Errorf("run() logged %q before failing, want nothing", out.String())
	}
}

func TestRunLogsTokenKeyIDsOnly(t *testing.T) {
	const seed = "0101010101010101010101010101010101010101010101010101010101010101"
	srv := httptest.NewTLSServer(nil)
	srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	getenv := func(key string) string {
		return map[string]string{
			config.EnvAWSRegion:    "ca-central-1",
			config.EnvTokenKeys:    "k1:" + seed,
			config.EnvAgentdURL:    "https://agentd.agentd.svc",
			config.EnvAgentdCAFile: ca,
		}[key]
	}

	if err := run(getenv, slog.New(slog.NewJSONHandler(&out, nil))); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if strings.Contains(out.String(), seed[:16]) {
		t.Errorf("log line %q shows the key seed", out.String())
	}
	if !strings.Contains(out.String(), `"token_key_ids":["k1"]`) {
		t.Errorf("log line %q does not name key k1", out.String())
	}
}

func TestRunRefusesMalformedTokenKeys(t *testing.T) {
	getenv := func(key string) string {
		return map[string]string{config.EnvAWSRegion: "ca-central-1", config.EnvTokenKeys: "k1:abc"}[key]
	}

	err := run(getenv, slog.New(slog.NewJSONHandler(io.Discard, nil)))

	if err == nil || !strings.Contains(err.Error(), config.EnvTokenKeys) {
		t.Fatalf("run() error = %v, want one naming %s", err, config.EnvTokenKeys)
	}
}
