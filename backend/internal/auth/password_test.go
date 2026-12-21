package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("HashPassword() prefix mismatch: %q", hash)
	}

	ok, err := VerifyPassword("correct-horse-battery-staple", hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = (%t, %v), want (true, nil)", ok, err)
	}

	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = (%t, %v), want (false, nil)", ok, err)
	}

	other, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("second HashPassword() error = %v", err)
	}
	if hash == other {
		t.Fatal("HashPassword() reused salt across calls")
	}
}

func TestHashPasswordRejectsEmpty(t *testing.T) {
	if _, err := HashPassword(""); err == nil {
		t.Fatal("HashPassword(\"\") error = nil, want error")
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	cases := []string{
		"",
		"plaintext",
		"$bcrypt$v=19$m=19456,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=18$m=19456,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=19junk$m=19456,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=0,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=2,p=1junk$AAAA$AAAA",
		"$argon2id$v=19$m=9999999,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=99,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=2,p=99$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=2,p=1$!!!$AAAA",
		"$argon2id$v=19$m=19456,t=2,p=1$AAAA$!!!",
	}

	for _, tc := range cases {
		ok, err := VerifyPassword("secret", tc)
		if ok || !errors.Is(err, ErrInvalidHash) {
			t.Errorf("VerifyPassword(%q) = (%t, %v), want (false, ErrInvalidHash)", tc, ok, err)
		}
	}
}

func TestDummyHashIsValidPHC(t *testing.T) {
	wantPrefix := fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$",
		argon2.Version, argonMemory, argonTime, argonThreads)
	if !strings.HasPrefix(dummyHash, wantPrefix) {
		t.Fatalf("dummyHash parameters drifted from production constants: got %q, want prefix %q", dummyHash, wantPrefix)
	}

	ok, err := VerifyPassword("any-password", dummyHash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(dummyHash) = (%t, %v), want (false, nil)", ok, err)
	}
}
