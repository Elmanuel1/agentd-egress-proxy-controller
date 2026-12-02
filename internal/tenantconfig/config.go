package tenantconfig

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
)

// EnvironmentVariable is the credential type the pair proxy swaps.
const EnvironmentVariable = "environment_variable"

// Credential is one credential with its rendered iron-proxy secrets entry.
type Credential struct {
	ID          string
	VaultID     string
	WorkspaceID string
	Type        string
	Archived    bool
	// Entry is one element of iron-proxy's `secrets` array.
	Entry json.RawMessage
}

// config is the full response. The proxy treats a response with any of `rules`, `secrets` or `transforms`
// present (null included) as a full config; `rules` and `transforms` are null so the proxy keeps its YAML
// allowlist and transforms.
type config struct {
	ConfigHash string            `json:"config_hash"`
	Rules      json.RawMessage   `json:"rules"`
	Secrets    []json.RawMessage `json:"secrets"`
	Transforms json.RawMessage   `json:"transforms"`
}

type hashOnly struct {
	ConfigHash string `json:"config_hash"`
}

// build keeps the pair's workspace's unarchived environment_variable credentials of the token's vaults,
// sorted by id so equal sets give byte-identical configs, which iron-proxy runs in one shared pipeline.
func build(pair model.Pair, vaults []string, credentials []Credential) (config, error) {
	kept := slices.DeleteFunc(slices.Clone(credentials), func(c Credential) bool {
		return c.WorkspaceID != pair.WorkspaceID || c.Type != EnvironmentVariable || c.Archived ||
			!slices.Contains(vaults, c.VaultID)
	})
	slices.SortFunc(kept, func(a, b Credential) int { return cmp.Compare(a.ID, b.ID) })
	secrets := make([]json.RawMessage, 0, len(kept))
	for _, c := range kept {
		secrets = append(secrets, c.Entry)
	}
	cfg := config{Rules: json.RawMessage("null"), Secrets: secrets, Transforms: json.RawMessage("null")}
	body, err := json.Marshal(cfg)
	if err != nil {
		return config{}, fmt.Errorf("encoding secrets: %w", err)
	}
	digest := sha256.Sum256(body)
	cfg.ConfigHash = "sha256:" + hex.EncodeToString(digest[:])
	return cfg, nil
}
