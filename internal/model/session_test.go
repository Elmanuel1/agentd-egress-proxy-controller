package model

import (
	"strings"
	"testing"
)

func TestValidSessionID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{id: "sesn_01ABCDEFGHIJKLMNOPQRSTUV", want: true},
		{id: "sesn_" + strings.Repeat("a", 20), want: true},
		{id: "sesn_" + strings.Repeat("Z", 32), want: true},
		{id: "sesn_" + strings.Repeat("a", 19)},
		{id: "sesn_" + strings.Repeat("a", 33)},
		{id: "sesn_01ABCDEFGHIJKLMNOPQRS/V"},
		{id: "sesn_01ABCDEFGHIJKLMNOPQRS.V"},
		{id: "sesn_01ABCDEFGHIJKLMNOPQRSéV"},
		{id: "wrkspc_01ABCDEFGHIJKLMNOPQRSTUV"},
		{id: ""},
	}
	for _, tt := range tests {
		if got := ValidSessionID(tt.id); got != tt.want {
			t.Errorf("ValidSessionID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestAudience(t *testing.T) {
	if got := (Pair{WorkspaceID: "wrkspc_1", EnvironmentID: "env_1"}).Audience(); got != "wrkspc_1/env_1" {
		t.Errorf("Audience() = %q", got)
	}
}
