// Package tenanttoken signs and verifies the session tokens a sandbox presents to its pair's iron-proxy.
package tenanttoken

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"log/slog"
	"strings"
)

type key struct {
	id      string
	private ed25519.PrivateKey
}

// KeyRing holds the Ed25519 signing keys. The first key signs; every key verifies, so a key can be rotated
// in front of the old one. Its formatted and logged forms show key ids only.
type KeyRing struct {
	keys []key
}

const maxKeyIDLength = 64

// ParseKeyRing parses comma-separated `<id>:<hex>` entries, each hex a 32-byte Ed25519 seed. Errors name the
// entry by position and never quote its value.
func ParseKeyRing(value string) (*KeyRing, error) {
	ring := &KeyRing{}
	seen := map[string]bool{}
	for i, entry := range strings.Split(value, ",") {
		id, seedHex, ok := strings.Cut(strings.TrimSpace(entry), ":")
		switch {
		case !ok:
			return nil, fmt.Errorf("entry %d is not <id>:<hex>", i+1)
		case !validKeyID(id):
			return nil, fmt.Errorf("entry %d has an id that is not 1 to %d of [A-Za-z0-9._-]", i+1, maxKeyIDLength)
		case seen[id]:
			return nil, fmt.Errorf("entry %d repeats key id %q", i+1, id)
		}
		seed, err := hex.DecodeString(seedHex)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("entry %d (key %q) is not %d bytes of hex", i+1, id, ed25519.SeedSize)
		}
		seen[id] = true
		ring.keys = append(ring.keys, key{id: id, private: ed25519.NewKeyFromSeed(seed)})
	}
	return ring, nil
}

func validKeyID(id string) bool {
	if id == "" || len(id) > maxKeyIDLength {
		return false
	}
	for _, c := range id {
		ok := c == '.' || c == '_' || c == '-' || ('0' <= c && c <= '9') || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')
		if !ok {
			return false
		}
	}
	return true
}

// IDs returns the key ids, the signing key first.
func (r *KeyRing) IDs() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, len(r.keys))
	for i, k := range r.keys {
		ids[i] = k.id
	}
	return ids
}

func (r *KeyRing) signing() key {
	return r.keys[0]
}

func (r *KeyRing) public(id string) (ed25519.PublicKey, bool) {
	for _, k := range r.keys {
		if k.id == id {
			public, ok := k.private.Public().(ed25519.PublicKey)
			return public, ok
		}
	}
	return nil, false
}

// PublicKeysPEM returns every key's public half as SPKI PEM blocks, the form iron-proxy reads from
// IRON_TENANT_PUBLIC_KEYS.
func (r *KeyRing) PublicKeysPEM() ([]byte, error) {
	var out []byte
	for _, k := range r.keys {
		der, err := x509.MarshalPKIXPublicKey(k.private.Public())
		if err != nil {
			return nil, fmt.Errorf("encoding public key %q: %w", k.id, err)
		}
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})...)
	}
	return out, nil
}

func (r *KeyRing) String() string {
	return "KeyRing{ids: [" + strings.Join(r.IDs(), " ") + "]}"
}

// Format makes every fmt verb, including %#v and %+v, print the ids only.
func (r *KeyRing) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(r.String()))
}

func (r *KeyRing) LogValue() slog.Value {
	return slog.AnyValue(r.IDs())
}
