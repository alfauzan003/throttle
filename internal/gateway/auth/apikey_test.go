package auth

import (
	"strings"
	"testing"
)

func TestGenerateKeyFormatAndUniqueness(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if a.Plain == b.Plain {
		t.Fatal("two generated keys collided")
	}
	if !strings.HasPrefix(a.Plain, "ai_live_") {
		t.Fatalf("missing prefix: %s", a.Plain)
	}
	if len(a.Plain) != 34 {
		t.Fatalf("want 34 chars, got %d", len(a.Plain))
	}
	if a.Last4 != a.Plain[len(a.Plain)-4:] {
		t.Fatal("last4 mismatch")
	}
	if a.Prefix != a.Plain[:10] {
		t.Fatal("prefix mismatch")
	}
}

func TestVerifyKeyRoundtrip(t *testing.T) {
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyKey(k.Plain, k.Hash) {
		t.Fatal("verify failed for matching key")
	}
	if VerifyKey("ai_live_wrongwrongwrongwrongwrong00", k.Hash) {
		t.Fatal("verify accepted wrong key")
	}
}

func TestPrefixHashStableAcrossCalls(t *testing.T) {
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	h1 := PrefixHash(k.Plain)
	h2 := PrefixHash(k.Plain)
	if h1 != h2 {
		t.Fatal("prefix hash should be deterministic")
	}
	if h1 == "" {
		t.Fatal("empty prefix hash")
	}
}

func TestPrefixHashDiffersAcrossKeys(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if PrefixHash(a.Plain) == PrefixHash(b.Plain) {
		t.Fatal("prefix hashes collided")
	}
}
