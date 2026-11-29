package config

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsAndSecretPersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WOQU_DATA_DIR", dir)
	t.Setenv("WOQU_PORT", "")
	t.Setenv("WOQU_JWT_SECRET", "")
	t.Setenv("WOQU_MASTER_KEY", "")
	t.Setenv("WOQU_DEV", "")
	t.Setenv("WOQU_ALLOW_PRIVATE_CLIP", "")
	t.Setenv("WOQU_TRUSTED_PROXIES", "")
	t.Setenv("WOQU_ALLOWED_ORIGINS", "")

	cfg1, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg1.Port != "8080" {
		t.Fatalf("expected default port 8080, got %q", cfg1.Port)
	}
	if len(cfg1.JWTSecret) != 32 || len(cfg1.MasterKey) != 32 {
		t.Fatalf("expected 32-byte secrets, got jwt=%d key=%d", len(cfg1.JWTSecret), len(cfg1.MasterKey))
	}
	if _, err := os.Stat(filepath.Join(dir, ".secrets.json")); err != nil {
		t.Fatalf("expected .secrets.json created: %v", err)
	}

	// Second load must reuse persisted secrets
	cfg2, err := Load()
	if err != nil {
		t.Fatalf("second Load failed: %v", err)
	}
	if !bytes.Equal(cfg1.JWTSecret, cfg2.JWTSecret) || !bytes.Equal(cfg1.MasterKey, cfg2.MasterKey) {
		t.Fatal("expected persisted secrets to match across reloads")
	}
}

func TestTrustedProxiesAndAllowedOrigins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WOQU_DATA_DIR", dir)
	t.Setenv("WOQU_PORT", "9090")
	t.Setenv("WOQU_DEV", "true")
	t.Setenv("WOQU_ALLOW_PRIVATE_CLIP", "yes")
	t.Setenv("WOQU_TRUSTED_PROXIES", "127.0.0.1, 10.0.0.0/8, ::1, invalid-cidr")
	t.Setenv("WOQU_ALLOWED_ORIGINS", "https://notes.example.com/, https://app.example.com:8443, javascript:alert(1)")

	hexKey := hex.EncodeToString(bytes.Repeat([]byte{0xAB}, 32))
	t.Setenv("WOQU_MASTER_KEY", hexKey)
	t.Setenv("WOQU_JWT_SECRET", "custom-jwt-passphrase")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Port != "9090" || !cfg.DevMode || !cfg.AllowPrivateClip {
		t.Fatalf("unexpected env values: port=%q dev=%v clip=%v", cfg.Port, cfg.DevMode, cfg.AllowPrivateClip)
	}
	if !bytes.Equal(cfg.MasterKey, bytes.Repeat([]byte{0xAB}, 32)) {
		t.Fatal("expected 64-char hex WOQU_MASTER_KEY to decode directly")
	}

	// Trusted proxies
	if !cfg.IsTrustedProxy("127.0.0.1:54321") {
		t.Fatal("expected 127.0.0.1 to be trusted")
	}
	if !cfg.IsTrustedProxy("10.24.5.9:1234") {
		t.Fatal("expected 10.0.0.0/8 CIDR to be trusted")
	}
	if !cfg.IsTrustedProxy("[::1]:443") {
		t.Fatal("expected ::1 to be trusted")
	}
	if cfg.IsTrustedProxy("203.0.113.5:8080") {
		t.Fatal("expected public IP not to be trusted")
	}

	// Allowed origins
	if !cfg.IsAllowedOrigin("https://notes.example.com") {
		t.Fatal("expected configured origin allowed")
	}
	if !cfg.IsAllowedOrigin("HTTPS://APP.EXAMPLE.COM:8443") {
		t.Fatal("expected case-insensitive origin match")
	}
	if !cfg.IsAllowedOrigin("http://localhost:5173") {
		t.Fatal("expected localhost allowed in dev mode")
	}
	if cfg.IsAllowedOrigin("https://evil.example.com") {
		t.Fatal("expected unlisted origin rejected")
	}
	cfg.DevMode = false
	if cfg.IsAllowedOrigin("http://localhost:5173") {
		t.Fatal("expected localhost rejected when DevMode is false")
	}
}
