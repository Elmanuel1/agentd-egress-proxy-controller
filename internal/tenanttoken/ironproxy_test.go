package tenanttoken

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

// ironProxyVerify applies the checks of iron-proxy's tenant token verifier, step for step:
// ironsh/iron-proxy internal/tenancy/token.go (ParsePublicKeys and Verifier.Verify) at upstream c33848a,
// the code that runs in each pair proxy. iron-proxy's package is internal, so it cannot be imported.
func ironProxyVerify(raw string, publicPEM []byte, issuer, audience string, now time.Time) error {
	const leeway, maxLifetime, maxUnixSeconds = 30 * time.Second, 24 * time.Hour, float64(1 << 40)
	var keys []ed25519.PublicKey
	for block, rest := pem.Decode(publicPEM); block != nil; block, rest = pem.Decode(rest) {
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		key, ok := parsed.(ed25519.PublicKey)
		if block.Type != "PUBLIC KEY" || err != nil || !ok {
			return errors.New("IRON_TENANT_PUBLIC_KEYS")
		}
		keys = append(keys, key)
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return errors.New("not a JWT")
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if decode(parts[0], &h) != nil || h.Alg != "EdDSA" {
		return errors.New("alg")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("malformed signature")
	}
	verified := false
	for _, key := range keys {
		verified = verified || ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), signature)
	}
	var c struct {
		Iss, Sub      string
		Aud           json.RawMessage
		Exp, Nbf, Iat *float64
	}
	switch {
	case !verified:
		return errors.New("signature")
	case decode(parts[1], &c) != nil:
		return errors.New("claims")
	case c.Iss != issuer:
		return errors.New("issuer")
	case string(c.Aud) != `"`+audience+`"`:
		return errors.New("audience")
	case c.Sub == "" || c.Exp == nil:
		return errors.New("subject or expiry missing")
	}
	for _, claim := range []*float64{c.Exp, c.Nbf, c.Iat} {
		if claim != nil && (math.IsNaN(*claim) || math.IsInf(*claim, 0) || *claim < 0 || *claim > maxUnixSeconds) {
			return errors.New("time claim out of range")
		}
	}
	expiresAt := time.Unix(int64(*c.Exp), 0)
	switch {
	case !now.Before(expiresAt.Add(leeway)):
		return errors.New("expired")
	case expiresAt.After(now.Add(maxLifetime + leeway)):
		return errors.New("lifetime exceeds 24h")
	case c.Iat != nil && now.Add(leeway).Before(time.Unix(int64(*c.Iat), 0)):
		return errors.New("issued in the future")
	}
	return nil
}

func TestTokensPassIronProxyVerification(t *testing.T) {
	r := ring(t, "k2:"+seedB+",k1:"+seedA)
	publicPEM, err := r.PublicKeysPEM()
	if err != nil {
		t.Fatal(err)
	}
	for _, ttl := range []time.Duration{time.Minute, time.Hour, MaxTTL} {
		raw, _, err := r.Sign(session, pair, []string{"vlt_1"}, start, ttl)
		if err != nil {
			t.Fatal(err)
		}
		if err := ironProxyVerify(raw, publicPEM, Issuer, pair.Audience(), start); err != nil {
			t.Errorf("ttl %s: iron-proxy would refuse the token: %v", ttl, err)
		}
		if err := ironProxyVerify(raw, publicPEM, Issuer, "wrkspc_1/env_2", start); err == nil {
			t.Errorf("ttl %s: another pair's proxy would accept the token", ttl)
		}
	}
	tooLong, _, _ := r.Sign(session, pair, nil, start, MaxTTL+time.Minute)
	if ironProxyVerify(tooLong, publicPEM, Issuer, pair.Audience(), start) == nil {
		t.Error("a token over 24 h passes, so the mirrored checks are not iron-proxy's")
	}
}
