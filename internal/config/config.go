// Package config reads the controller's settings from environment variables.
package config

import (
	"errors"
	"strings"
)

const (
	EnvAWSRegion     = "AWS_REGION"
	EnvSecretsRegion = "AGENTD_EPC_SECRETS_REGION"
)

// ErrMissingAWSRegion is returned when AWS_REGION is unset or blank. The region is never guessed: EKS Auto Mode
// pods cannot reach IMDS, and a wrong region fails every secret read.
var ErrMissingAWSRegion = errors.New(EnvAWSRegion + " is required")

type Config struct {
	AWSRegion string
	// SecretsRegion is rendered as the region of each proxy's secret source.
	SecretsRegion string
}

// FromEnv builds a Config from getenv, usually os.Getenv. A blank value counts as unset.
func FromEnv(getenv func(string) string) (Config, error) {
	region := strings.TrimSpace(getenv(EnvAWSRegion))
	if region == "" {
		return Config{}, ErrMissingAWSRegion
	}
	secretsRegion := strings.TrimSpace(getenv(EnvSecretsRegion))
	if secretsRegion == "" {
		secretsRegion = region
	}
	return Config{AWSRegion: region, SecretsRegion: secretsRegion}, nil
}
