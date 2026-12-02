package tenanttoken

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

const (
	seedA = "0101010101010101010101010101010101010101010101010101010101010101"
	seedB = "0202020202020202020202020202020202020202020202020202020202020202"
)

func TestParseKeyRing(t *testing.T) {
	ring, err := ParseKeyRing(" k2:" + seedB + ", k1:" + seedA)
	if err != nil {
		t.Fatalf("ParseKeyRing() error = %v", err)
	}
	if got := ring.IDs(); !slices.Equal(got, []string{"k2", "k1"}) {
		t.Errorf("IDs() = %v, want [k2 k1]", got)
	}
	if got := ring.signing().id; got != "k2" {
		t.Errorf("signing key = %q, want the first, k2", got)
	}
}

func TestParseKeyRingRefusals(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{name: "no colon", value: seedA},
		{name: "empty id", value: ":" + seedA},
		{name: "id with a space", value: "k 1:" + seedA},
		{name: "id too long", value: strings.Repeat("k", 65) + ":" + seedA},
		{name: "not hex", value: "k1:" + strings.Repeat("zz", 32)},
		{name: "31 bytes", value: "k1:" + seedA[:62]},
		{name: "33 bytes", value: "k1:" + seedA + "01"},
		{name: "repeated id", value: "k1:" + seedA + ",k1:" + seedB},
		{name: "empty second entry", value: "k1:" + seedA + ","},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseKeyRing(tt.value)
			if err == nil {
				t.Fatal("ParseKeyRing() error = nil, want a refusal")
			}
			if strings.Contains(err.Error(), seedA[:16]) || strings.Contains(err.Error(), seedB[:16]) {
				t.Errorf("error %q quotes a seed", err)
			}
		})
	}
}

func TestKeyRingShowsIDsOnly(t *testing.T) {
	ring, err := ParseKeyRing("k1:" + seedA)
	if err != nil {
		t.Fatal(err)
	}
	type holder struct{ Keys *KeyRing }
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("keys", "ring", ring, "holder", holder{ring})
	outputs := []string{
		fmt.Sprint(ring), fmt.Sprintf("%v %+v %#v %s %q", ring, ring, ring, ring, ring),
		fmt.Sprintf("%+v %#v", holder{ring}, holder{ring}), logged.String(),
	}
	private := ring.signing().private
	secrets := []string{seedA[:16], fmt.Sprintf("%x", private[:8])}
	for _, out := range outputs {
		if !strings.Contains(out, "k1") {
			t.Errorf("output %q does not name key k1", out)
		}
		for _, secret := range secrets {
			if strings.Contains(out, secret) {
				t.Errorf("output %q shows key material %q", out, secret)
			}
		}
	}
}

func TestPublicKeysPEMParsesAsEd25519(t *testing.T) {
	ring, err := ParseKeyRing("k1:" + seedA + ",k2:" + seedB)
	if err != nil {
		t.Fatal(err)
	}
	data, err := ring.PublicKeysPEM()
	if err != nil {
		t.Fatalf("PublicKeysPEM() error = %v", err)
	}
	var got []ed25519.PublicKey
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "PUBLIC KEY" {
			t.Fatalf("block type %q, want PUBLIC KEY", block.Type)
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			t.Fatalf("ParsePKIXPublicKey() error = %v", err)
		}
		key, ok := parsed.(ed25519.PublicKey)
		if !ok {
			t.Fatalf("public key is %T, want ed25519.PublicKey", parsed)
		}
		got = append(got, key)
	}
	if len(got) != 2 {
		t.Fatalf("got %d keys, want 2", len(got))
	}
	for i, id := range []string{"k1", "k2"} {
		want, _ := ring.public(id)
		if !want.Equal(got[i]) {
			t.Errorf("PEM key %d is not key %s", i, id)
		}
	}
}
