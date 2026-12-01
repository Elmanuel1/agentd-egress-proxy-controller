// Command agentd-egress-proxy-controller runs one stock iron-proxy per (workspace, cloud environment) pair of agentd.
package main

import (
	"log/slog"
	"os"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(os.Getenv, logger); err != nil {
		logger.Error("controller cannot start", "error", err)
		os.Exit(1)
	}
}

func run(getenv func(string) string, logger *slog.Logger) error {
	cfg, err := config.FromEnv(getenv)
	if err != nil {
		return err
	}
	logger.Info("controller configured", "aws_region", cfg.AWSRegion, "secrets_region", cfg.SecretsRegion)
	return nil
}
