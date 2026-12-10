package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestEncryptDecryptAESGCM(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	secret := []byte("super-secret-db-url")
	ct, err := EncryptAESGCM(key, secret)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	pt, err := DecryptAESGCM(key, ct)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if string(pt) != string(secret) {
		t.Fatalf("got %q, want %q", pt, secret)
	}
}

func TestVerifyGitHubSignature(t *testing.T) {
	secret := "webhook-test-secret"
	body := []byte(`{"ref":"refs/heads/main"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	if !VerifyGitHubSignature(secret, body, validSig) {
		t.Fatal("expected valid signature to pass")
	}
	if VerifyGitHubSignature(secret, body, "sha256=deadbeef") {
		t.Fatal("expected invalid signature to fail")
	}
	if VerifyGitHubSignature(secret, body, "invalid-format") {
		t.Fatal("expected malformed signature header to fail")
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("hash failed: %v", err)
	}
	if !VerifyPassword("correct-horse-battery", hash) {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("expected wrong password to fail")
	}
}

func TestMaskSecret(t *testing.T) {
	if got := MaskSecret("abc"); got != "****" {
		t.Fatalf("got %q, want ****", got)
	}
	if got := MaskSecret("mysecret1234"); got != "****1234" {
		t.Fatalf("got %q, want ****1234", got)
	}
}
