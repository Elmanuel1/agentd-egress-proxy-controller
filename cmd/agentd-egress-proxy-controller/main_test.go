package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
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
	if line["level"] != "INFO" || line["aws_region"] != "ca-central-1" || line["secrets_region"] != "ca-central-1" {
		t.Errorf("log line = %v, want INFO with both regions ca-central-1", line)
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
