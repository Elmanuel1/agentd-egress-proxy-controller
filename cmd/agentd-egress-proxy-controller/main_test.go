package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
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
