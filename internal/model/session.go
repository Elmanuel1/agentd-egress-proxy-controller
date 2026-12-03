// Package model holds the identifiers the controller's endpoints share.
package model

import (
	"net/netip"
	"strings"
)

// Pair is one (workspace, environment) pair, served by one proxy.
type Pair struct {
	WorkspaceID   string
	EnvironmentID string
}

// Audience is the pair's tenant token audience: `<workspace id>/<environment id>`.
func (p Pair) Audience() string {
	return p.WorkspaceID + "/" + p.EnvironmentID
}

// Sandbox is a session's live sandbox: its SandboxClaim exists and is not being deleted.
type Sandbox struct {
	Pair Pair
	// PodIP is the zero Addr while the sandbox has no pod.
	PodIP netip.Addr
}

// Matches agentd's own id check (crates/shared/src/id.rs): `sesn_` and 20 to 32 ASCII letters or digits.
const (
	sessionPrefix  = "sesn_"
	sessionBodyMin = 20
	sessionBodyMax = 32
)

// ValidSessionID reports whether id is a well formed agentd session id.
func ValidSessionID(id string) bool {
	body, ok := strings.CutPrefix(id, sessionPrefix)
	if !ok || len(body) < sessionBodyMin || len(body) > sessionBodyMax {
		return false
	}
	for i := range len(body) {
		c := body[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}
