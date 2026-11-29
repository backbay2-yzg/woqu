package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const MaxPasswordBytes = 72

var ErrPasswordTooLong = errors.New("密码长度不能超过 72 字节")

// SessionClaims extends jwt.RegisteredClaims with a revocable token version.
type SessionClaims struct {
	TokenVersion int64 `json:"ver,omitempty"`
	jwt.RegisteredClaims
}

// ShareAccessClaims authorizes read-only asset access for an unlocked public share.
type ShareAccessClaims struct {
	ShareToken string `json:"share_token"`
	PageID     string `json:"page_id"`
	jwt.RegisteredClaims
}

// Encrypt encrypts plaintext using AES-256-GCM and returns a base64 encoded payload.
func Encrypt(plaintext string, key []byte) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errors.New("encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts a base64 encoded AES-256-GCM payload.
func Decrypt(ciphertextB64 string, key []byte) (string, error) {
	if ciphertextB64 == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", errors.New("decryption key must be 32 bytes")
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// MaskSecret masks an API key for safe display in API responses.
func MaskSecret(secret string) string {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 8 {
		return "****"
	}
	return trimmed[:3] + "****" + trimmed[len(trimmed)-4:]
}

// HashPassword hashes a plaintext password with bcrypt after enforcing the 72-byte bcrypt limit.
func HashPassword(password string) (string, error) {
	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

// CheckPassword verifies a plaintext password against a bcrypt hash.
func CheckPassword(password, hash string) bool {
	if hash == "" || len(password) > MaxPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateJWT creates a signed HS256 JWT token for the workspace owner (version 0).
func GenerateJWT(secret []byte, subject string, ttl time.Duration) (string, error) {
	return GenerateSessionJWT(secret, subject, 0, ttl)
}

// GenerateSessionJWT creates a signed HS256 JWT token embedding a revocable token version.
func GenerateSessionJWT(secret []byte, subject string, tokenVersion int64, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := SessionClaims{
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secret)
}

// VerifyJWT validates an HS256 JWT token and returns the subject claim.
func VerifyJWT(secret []byte, tokenStr string) (string, error) {
	sub, _, err := VerifySessionJWT(secret, tokenStr)
	return sub, err
}

// VerifySessionJWT validates an HS256 session JWT token and returns the subject and token version.
func VerifySessionJWT(secret []byte, tokenStr string) (string, int64, error) {
	token, err := jwt.ParseWithClaims(
		tokenStr,
		&SessionClaims{},
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", 0, err
	}
	claims, ok := token.Claims.(*SessionClaims)
	if !ok || !token.Valid {
		return "", 0, errors.New("invalid token")
	}
	return claims.Subject, claims.TokenVersion, nil
}

// GenerateShareJWT creates a signed short-lived token granting asset read access for a public share.
func GenerateShareJWT(secret []byte, shareToken, pageID string, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := ShareAccessClaims{
		ShareToken: shareToken,
		PageID:     pageID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "share",
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secret)
}

// VerifyShareJWT validates a signed public-share access token and returns its shareToken and pageID.
func VerifyShareJWT(secret []byte, tokenStr string) (string, string, error) {
	token, err := jwt.ParseWithClaims(
		tokenStr,
		&ShareAccessClaims{},
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", "", err
	}
	claims, ok := token.Claims.(*ShareAccessClaims)
	if !ok || !token.Valid || claims.Subject != "share" || claims.ShareToken == "" || claims.PageID == "" {
		return "", "", errors.New("invalid share token")
	}
	return claims.ShareToken, claims.PageID, nil
}

// GenerateRandomHex returns a cryptographically random hex string of 2*numBytes characters.
func GenerateRandomHex(numBytes int) (string, error) {
	if numBytes <= 0 {
		return "", errors.New("numBytes must be positive")
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
