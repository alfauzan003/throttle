package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	KeyPrefix    = "ai_live_"
	keyRandomLen = 26
	prefixLen    = 10
)

const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

type GeneratedKey struct {
	Plain  string
	Prefix string
	Last4  string
	Hash   string
}

func GenerateKey() (GeneratedKey, error) {
	body := make([]byte, keyRandomLen)
	buf := make([]byte, keyRandomLen)
	if _, err := rand.Read(buf); err != nil {
		return GeneratedKey{}, fmt.Errorf("rand: %w", err)
	}
	for i, b := range buf {
		body[i] = alphabet[int(b)%len(alphabet)]
	}

	plain := KeyPrefix + string(body)
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return GeneratedKey{}, fmt.Errorf("bcrypt: %w", err)
	}

	return GeneratedKey{
		Plain:  plain,
		Prefix: plain[:prefixLen],
		Last4:  plain[len(plain)-4:],
		Hash:   string(hash),
	}, nil
}

func VerifyKey(plain, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

func PrefixHash(plain string) string {
	if len(plain) < prefixLen {
		return ""
	}
	sum := sha256.Sum256([]byte(plain[:prefixLen]))
	return hex.EncodeToString(sum[:])
}

func ParsePlainKey(s string) (string, error) {
	if len(s) != len(KeyPrefix)+keyRandomLen {
		return "", fmt.Errorf("invalid key length")
	}
	if s[:len(KeyPrefix)] != KeyPrefix {
		return "", fmt.Errorf("invalid key prefix")
	}
	return s, nil
}
