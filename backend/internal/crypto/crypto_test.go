package crypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestEncryptDecrypt(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	plain := "sk-proj-secret-1234567890-中文测试"

	enc, err := Encrypt(plain, key)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if enc == plain || enc == "" {
		t.Fatalf("expected encrypted output, got %q", enc)
	}

	dec, err := Decrypt(enc, key)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if dec != plain {
		t.Fatalf("expected %q, got %q", plain, dec)
	}

	wrongKey := bytes.Repeat([]byte{0x99}, 32)
	if _, err := Decrypt(enc, wrongKey); err == nil {
		t.Fatalf("expected decryption error with wrong key")
	}
}

func TestPasswordAndJWT(t *testing.T) {
	hash, err := HashPassword("my-strong-pass")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !CheckPassword("my-strong-pass", hash) {
		t.Fatal("expected password to match")
	}
	if CheckPassword("wrong", hash) {
		t.Fatal("expected wrong password to fail")
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("expected ErrPasswordTooLong for 73-byte password, got %v", err)
	}

	secret := []byte("super-secret-signing-key-32-bytes!!")
	tok, err := GenerateJWT(secret, "owner", time.Hour)
	if err != nil {
		t.Fatalf("GenerateJWT failed: %v", err)
	}
	sub, err := VerifyJWT(secret, tok)
	if err != nil || sub != "owner" {
		t.Fatalf("VerifyJWT failed: sub=%q err=%v", sub, err)
	}

	vTok, err := GenerateSessionJWT(secret, "owner", 7, time.Hour)
	if err != nil {
		t.Fatalf("GenerateSessionJWT failed: %v", err)
	}
	sub, ver, err := VerifySessionJWT(secret, vTok)
	if err != nil || sub != "owner" || ver != 7 {
		t.Fatalf("VerifySessionJWT failed: sub=%q ver=%d err=%v", sub, ver, err)
	}

	sTok, err := GenerateShareJWT(secret, "shareTok123", "page-42", time.Hour)
	if err != nil {
		t.Fatalf("GenerateShareJWT failed: %v", err)
	}
	st, pid, err := VerifyShareJWT(secret, sTok)
	if err != nil || st != "shareTok123" || pid != "page-42" {
		t.Fatalf("VerifyShareJWT failed: st=%q pid=%q err=%v", st, pid, err)
	}
	// Share token must not verify as owner session
	if sSub, _, err := VerifySessionJWT(secret, sTok); err == nil && sSub == "owner" {
		t.Fatal("share token must never authenticate as owner")
	}
}

func TestMaskSecret(t *testing.T) {
	if got := MaskSecret("sk-1234567890abcdef"); got != "sk-****cdef" {
		t.Fatalf("unexpected mask: %s", got)
	}
	if got := MaskSecret("short"); got != "****" {
		t.Fatalf("unexpected short mask: %s", got)
	}
}

func TestVerifyJWTRejectsMissingExpAndWrongAlg(t *testing.T) {
	secret := []byte("super-secret-signing-key-32-bytes!!")

	// Token without exp claim must be rejected
	noExpTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: "owner",
	}).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyJWT(secret, noExpTok); err == nil {
		t.Fatal("expected VerifyJWT to reject token without exp claim")
	}

	// HS512 token must be rejected when HS256 is required
	hs512Tok, err := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.RegisteredClaims{
		Subject:   "owner",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyJWT(secret, hs512Tok); err == nil {
		t.Fatal("expected VerifyJWT to reject HS512 token")
	}

	if _, err := GenerateRandomHex(0); err == nil {
		t.Fatal("expected GenerateRandomHex(0) to fail")
	}
}
