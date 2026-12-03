// Package config reads the controller's settings from environment variables.
package config

import (
	"errors"
	"strings"
)

const (
	EnvAWSRegion     = "AWS_REGION"
	EnvSecretsRegion = "AGENTD_EPC_SECRETS_REGION" //nolint:gosec // G101: a variable name, not a credential.
)

// ErrMissingAWSRegion is returned when AWS_REGION is unset or blank.
var ErrMissingAWSRegion = errors.New(EnvAWSRegion + " is required")

type Config struct {
	AWSRegion string
	// SecretsRegion is rendered as the region of each proxy's secret source.
	SecretsRegion string
	Tokens        Tokens
}

// FromEnv treats a blank value as unset.
func FromEnv(getenv func(string) string) (Config, error) {
	region := strings.TrimSpace(getenv(EnvAWSRegion))
	if region == "" {
		return Config{}, ErrMissingAWSRegion
	}
	secretsRegion := strings.TrimSpace(getenv(EnvSecretsRegion))
	if secretsRegion == "" {
		secretsRegion = region
	}
	tokens, err := tokensFromEnv(getenv)
	if err != nil {
		return Config{}, err
	}
	return Config{AWSRegion: region, SecretsRegion: secretsRegion, Tokens: tokens}, nil
}
