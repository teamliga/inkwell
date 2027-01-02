// Package secretbox encrypts fields at rest (Twitch tokens, the integrations'
// secrets) with AES-256-GCM under the key in INKWELL_SECRET_KEY.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

var (
	ErrKey  = errors.New("INKWELL_SECRET_KEY must be 64 hex characters or the base64 of 32 bytes")
	ErrOpen = errors.New("secretbox: can't decrypt (wrong key, data or context)")
)

type Box struct{ aead cipher.AEAD }

// FromKey reads a key as INKWELL_SECRET_KEY holds it. An empty key is no box
// (nil, nil): the features that need one are off.
func FromKey(s string) (*Box, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	key := decodeKey(s)
	if len(key) != 32 {
		return nil, ErrKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead}, nil
}

func decodeKey(s string) []byte {
	// 64 hex characters are valid base64 too (of 48 bytes), so hex goes first.
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return b
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b
		}
	}
	return nil
}

// Seal encrypts plaintext bound to context (e.g. the row's owner), which Open
// must be given again.
func (b *Box) Seal(plaintext, context []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize(), b.aead.NonceSize()+len(plaintext)+b.aead.Overhead())
	rand.Read(nonce)
	return b.aead.Seal(nonce, nonce, plaintext, context)
}

func (b *Box) Open(sealed, context []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, ErrOpen
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], context)
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}
