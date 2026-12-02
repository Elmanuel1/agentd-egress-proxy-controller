package tenanttoken

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
)

// Issuer is the `iss` of every token, and the issuer each pair's iron-proxy requires.
const Issuer = "agentd-epc"

// MaxTTL is iron-proxy's limit on how far ahead a tenant token may expire.
const MaxTTL = 24 * time.Hour

const algorithm = "EdDSA"

type Claims struct {
	Issuer    string   `json:"iss"`
	Subject   string   `json:"sub"`
	Audience  string   `json:"aud"`
	Vaults    []string `json:"vaults"`
	IssuedAt  int64    `json:"iat"`
	ExpiresAt int64    `json:"exp"`
	ID        string   `json:"jti"`
}

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ,omitempty"`
	Kid string `json:"kid"`
}

// Sign returns a token for the session in the pair, signed with the ring's first key, and its claims.
func (r *KeyRing) Sign(sessionID string, pair model.Pair, vaults []string, now time.Time, ttl time.Duration) (string, Claims, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", Claims{}, fmt.Errorf("reading jti: %w", err)
	}
	if vaults == nil {
		vaults = []string{}
	}
	claims := Claims{
		Issuer:    Issuer,
		Subject:   sessionID,
		Audience:  pair.Audience(),
		Vaults:    vaults,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(ttl).Unix(),
		ID:        hex.EncodeToString(jti),
	}
	k := r.keys[0]
	h, err := json.Marshal(header{Alg: algorithm, Typ: "JWT", Kid: k.id})
	if err != nil {
		return "", Claims{}, fmt.Errorf("encoding header: %w", err)
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", Claims{}, fmt.Errorf("encoding claims: %w", err)
	}
	signed := segment(h) + "." + segment(c)
	return signed + "." + segment(ed25519.Sign(k.private, []byte(signed))), claims, nil
}

// ErrInvalid is returned for every token that fails a check; the wrapped reason never quotes the token.
var ErrInvalid = errors.New("invalid session token")

// Verify checks the token's signature (EdDSA by the key its `kid` names), issuer, audience, subject, and an
// expiry in the next MaxTTL.
func (r *KeyRing) Verify(raw, audience string, now time.Time) (Claims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Claims{}, fmt.Errorf("%w: not a JWT", ErrInvalid)
	}
	var h header
	if err := decode(parts[0], &h); err != nil {
		return Claims{}, fmt.Errorf("%w: header", ErrInvalid)
	}
	if h.Alg != algorithm {
		return Claims{}, fmt.Errorf("%w: alg %q", ErrInvalid, h.Alg)
	}
	public, ok := r.public(h.Kid)
	if !ok {
		return Claims{}, fmt.Errorf("%w: unknown kid %q", ErrInvalid, h.Kid)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(public, []byte(parts[0]+"."+parts[1]), signature) {
		return Claims{}, fmt.Errorf("%w: signature", ErrInvalid)
	}
	var c Claims
	if err := decode(parts[1], &c); err != nil {
		return Claims{}, fmt.Errorf("%w: claims", ErrInvalid)
	}
	switch {
	case c.Issuer != Issuer:
		return Claims{}, fmt.Errorf("%w: issuer", ErrInvalid)
	case c.Audience != audience:
		return Claims{}, fmt.Errorf("%w: audience", ErrInvalid)
	case !model.ValidSessionID(c.Subject):
		return Claims{}, fmt.Errorf("%w: subject", ErrInvalid)
	case now.Unix() >= c.ExpiresAt:
		return Claims{}, fmt.Errorf("%w: expired", ErrInvalid)
	case c.ExpiresAt > now.Add(MaxTTL).Unix():
		return Claims{}, fmt.Errorf("%w: lifetime exceeds %s", ErrInvalid, MaxTTL)
	}
	return c, nil
}

func segment(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func decode(s string, into any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}
