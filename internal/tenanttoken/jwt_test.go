package tenanttoken

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/model"
)

const session = "sesn_01ABCDEFGHIJKLMNOPQRSTUV"

var (
	pair  = model.Pair{WorkspaceID: "wrkspc_1", EnvironmentID: "env_1"}
	start = time.Unix(1_800_000_000, 0)
)

func ring(t *testing.T, value string) *KeyRing {
	t.Helper()
	r, err := ParseKeyRing(value)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSignClaims(t *testing.T) {
	r := ring(t, "k1:"+seedA)
	raw, claims, err := r.Sign(session, pair, []string{"vlt_1", "vlt_2"}, start, time.Hour)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	var h header
	if err := decode(strings.Split(raw, ".")[0], &h); err != nil {
		t.Fatal(err)
	}
	if h != (header{Alg: "EdDSA", Typ: "JWT", Kid: "k1"}) {
		t.Errorf("header = %+v", h)
	}
	got, err := r.Verify(raw, "wrkspc_1/env_1", start)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(got.ID) {
		t.Errorf("jti = %q, want 128 bits as hex", got.ID)
	}
	want := Claims{Issuer: "agentd-epc", Subject: session, Audience: "wrkspc_1/env_1", Vaults: []string{"vlt_1", "vlt_2"},
		IssuedAt: start.Unix(), ExpiresAt: start.Add(time.Hour).Unix(), ID: got.ID}
	if !equalClaims(got, want) || !equalClaims(claims, want) {
		t.Errorf("claims = %+v, returned %+v, want %+v", got, claims, want)
	}
	_, second, _ := r.Sign(session, pair, nil, start, time.Hour)
	if second.ID == got.ID {
		t.Error("two tokens share a jti")
	}
	if second.Vaults == nil {
		t.Error("vaults is null for a session with no vaults, want []")
	}
}

func equalClaims(a, b Claims) bool {
	return slices.Equal(a.Vaults, b.Vaults) && a.Issuer == b.Issuer && a.Subject == b.Subject &&
		a.Audience == b.Audience && a.IssuedAt == b.IssuedAt && a.ExpiresAt == b.ExpiresAt && a.ID == b.ID
}

func TestVerifyAcceptsAnyKeyOfTheRing(t *testing.T) {
	old := ring(t, "k1:"+seedA)
	raw, _, _ := old.Sign(session, pair, nil, start, time.Hour)
	rotated := ring(t, "k2:"+seedB+",k1:"+seedA)
	if _, err := rotated.Verify(raw, pair.Audience(), start); err != nil {
		t.Errorf("Verify() after rotation error = %v, want the old key to still verify", err)
	}
}

func TestVerifyRefusals(t *testing.T) {
	r := ring(t, "k1:"+seedA)
	good, _, _ := r.Sign(session, pair, nil, start, time.Hour)
	parts := strings.Split(good, ".")
	tests := []struct {
		name     string
		raw      string
		audience string
		now      time.Time
	}{
		{name: "not a JWT", raw: "abc"},
		{name: "header not base64 JSON", raw: "!!." + parts[1] + "." + parts[2]},
		{name: "alg none", raw: forge(t, map[string]any{"alg": "none", "kid": "k1"}, claimsOf(t, parts[1]), nil)},
		{name: "alg HS256", raw: forge(t, map[string]any{"alg": "HS256", "kid": "k1"}, claimsOf(t, parts[1]), hs256)},
		{name: "unknown kid", raw: forge(t, map[string]any{"alg": "EdDSA", "kid": "k9"}, claimsOf(t, parts[1]), nil)},
		{name: "tampered signature", raw: parts[0] + "." + parts[1] + "." + flipFirst(parts[2])},
		{name: "expires more than 24 h ahead", raw: resign(t, r, func(c map[string]any) { c["exp"] = start.Add(MaxTTL + time.Minute).Unix() })},
		{name: "tampered claims", raw: parts[0] + "." + segment([]byte(`{"iss":"agentd-epc"}`)) + "." + parts[2]},
		{name: "signed by a key not in the ring", raw: signWith(t, "k1:"+seedB)},
		{name: "wrong audience", raw: good, audience: "wrkspc_1/env_2"},
		{name: "expired", raw: good, now: start.Add(time.Hour)},
		{name: "wrong issuer", raw: resign(t, r, func(c map[string]any) { c["iss"] = "someone" })},
		{name: "bad subject", raw: resign(t, r, func(c map[string]any) { c["sub"] = "sesn_x" })},
		{name: "no expiry", raw: resign(t, r, func(c map[string]any) { delete(c, "exp") })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			audience, now := pair.Audience(), start
			if tt.audience != "" {
				audience = tt.audience
			}
			if !tt.now.IsZero() {
				now = tt.now
			}
			if _, err := r.Verify(tt.raw, audience, now); !errors.Is(err, ErrInvalid) {
				t.Errorf("Verify() error = %v, want ErrInvalid", err)
			}
		})
	}
}

func claimsOf(t *testing.T, s string) map[string]any {
	t.Helper()
	var c map[string]any
	if err := decode(s, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func hs256(signed []byte) []byte {
	mac := hmac.New(sha256.New, []byte(seedA))
	mac.Write(signed)
	return mac.Sum(nil)
}

func forge(t *testing.T, h, c map[string]any, sign func([]byte) []byte) string {
	t.Helper()
	hb, _ := json.Marshal(h)
	cb, _ := json.Marshal(c)
	signed := segment(hb) + "." + segment(cb)
	if sign == nil {
		return signed + "."
	}
	return signed + "." + segment(sign([]byte(signed)))
}

func signWith(t *testing.T, value string) string {
	t.Helper()
	raw, _, err := ring(t, value).Sign(session, pair, nil, start, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func resign(t *testing.T, r *KeyRing, edit func(map[string]any)) string {
	t.Helper()
	parts := strings.Split(signWith(t, "k1:"+seedA), ".")
	c := claimsOf(t, parts[1])
	edit(c)
	k := r.keys[0]
	return forge(t, map[string]any{"alg": "EdDSA", "kid": k.id}, c, func(b []byte) []byte { return ed25519.Sign(k.private, b) })
}

// flipFirst changes the first character of a base64url segment, so the decoded bytes differ.
func flipFirst(s string) string {
	if s[0] == 'A' {
		return "B" + s[1:]
	}
	return "A" + s[1:]
}
