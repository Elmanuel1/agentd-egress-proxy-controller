package config

import (
	"errors"
	"testing"
)

// noTokens is the token config with every token variable unset.
var noTokens = Tokens{TTL: DefaultSessionTokenTTL}

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestFromEnv(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{
			name: "secrets region defaults to AWS_REGION",
			env:  map[string]string{EnvAWSRegion: "ca-central-1"},
			want: Config{AWSRegion: "ca-central-1", SecretsRegion: "ca-central-1", Tokens: noTokens},
		},
		{
			name: "blank secrets region defaults to AWS_REGION",
			env:  map[string]string{EnvAWSRegion: "ca-central-1", EnvSecretsRegion: "  "},
			want: Config{AWSRegion: "ca-central-1", SecretsRegion: "ca-central-1", Tokens: noTokens},
		},
		{
			name: "secrets region set",
			env:  map[string]string{EnvAWSRegion: "ca-central-1", EnvSecretsRegion: "us-east-1"},
			want: Config{AWSRegion: "ca-central-1", SecretsRegion: "us-east-1", Tokens: noTokens},
		},
		{
			name: "surrounding spaces trimmed",
			env:  map[string]string{EnvAWSRegion: " ca-central-1\n", EnvSecretsRegion: " us-east-1 "}, //nolint:gosec // G101: region values, not credentials.
			want: Config{AWSRegion: "ca-central-1", SecretsRegion: "us-east-1", Tokens: noTokens},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromEnv(env(tt.env))
			if err != nil {
				t.Fatalf("FromEnv() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("FromEnv() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFromEnvRefusesMissingAWSRegion(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "unset", env: map[string]string{}},
		{name: "blank", env: map[string]string{EnvAWSRegion: " \t"}},
		{name: "unset with secrets region set", env: map[string]string{EnvSecretsRegion: "us-east-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromEnv(env(tt.env))
			if !errors.Is(err, ErrMissingAWSRegion) {
				t.Fatalf("FromEnv() error = %v, want %v", err, ErrMissingAWSRegion)
			}
		})
	}
}
