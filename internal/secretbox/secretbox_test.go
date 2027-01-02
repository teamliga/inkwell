package secretbox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

const hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func TestRoundTrip(t *testing.T) {
	b, err := FromKey(hexKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed := b.Seal([]byte("oauth-token"), []byte("streamer:3"))
	if bytes.Contains(sealed, []byte("oauth")) {
		t.Fatal("sealed holds the plaintext")
	}
	if again := b.Seal([]byte("oauth-token"), []byte("streamer:3")); bytes.Equal(again, sealed) {
		t.Fatal("two seals share a nonce")
	}
	plain, err := b.Open(sealed, []byte("streamer:3"))
	if err != nil || string(plain) != "oauth-token" {
		t.Fatalf("open = %q, %v", plain, err)
	}
	if _, err := b.Open(sealed, []byte("streamer:4")); !errors.Is(err, ErrOpen) {
		t.Fatalf("open with another context: %v", err)
	}
	other, _ := FromKey(strings.Repeat("ab", 32))
	if _, err := other.Open(sealed, []byte("streamer:3")); !errors.Is(err, ErrOpen) {
		t.Fatalf("open with another key: %v", err)
	}
	if _, err := b.Open(sealed[:10], []byte("streamer:3")); !errors.Is(err, ErrOpen) {
		t.Fatalf("open truncated: %v", err)
	}
}

func TestFromKey(t *testing.T) {
	if b, err := FromKey("  "); b != nil || err != nil {
		t.Fatalf("empty key = %v, %v", b, err)
	}
	raw := bytes.Repeat([]byte{7}, 32)
	for _, k := range []string{hexKey, base64.StdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)} {
		if b, err := FromKey(k); b == nil || err != nil {
			t.Fatalf("%q = %v, %v", k, b, err)
		}
	}
	for _, k := range []string{"geheim", hexKey[:62], base64.StdEncoding.EncodeToString(raw[:16]), strings.Repeat("zz", 32)} {
		if _, err := FromKey(k); !errors.Is(err, ErrKey) {
			t.Fatalf("%q: %v", k, err)
		}
	}
}
