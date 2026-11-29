package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Config holds runtime configuration for the Woqu server.
type Config struct {
	Port             string
	DataDir          string
	DBPath           string
	UploadsDir       string
	JWTSecret        []byte
	MasterKey        []byte
	InitialPassword  string
	DevMode          bool
	AllowPrivateClip bool
	TrustedProxies   []netip.Prefix
	AllowedOrigins   []string
}

type persistedSecrets struct {
	JWTSecretHex string `json:"jwt_secret_hex"`
	MasterKeyHex string `json:"master_key_hex"`
}

// Load reads configuration from environment variables and ensures persistent secrets exist.
func Load() (*Config, error) {
	port := strings.TrimSpace(os.Getenv("WOQU_PORT"))
	if port == "" {
		port = "8080"
	}

	dataDir := strings.TrimSpace(os.Getenv("WOQU_DATA_DIR"))
	if dataDir == "" {
		dataDir = "./data"
	}
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}

	uploadsDir := filepath.Join(absDataDir, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return nil, err
	}

	secrets, err := loadOrCreateSecrets(filepath.Join(absDataDir, ".secrets.json"))
	if err != nil {
		return nil, err
	}

	jwtSecret := secrets.jwtSecret
	if envJWT := os.Getenv("WOQU_JWT_SECRET"); envJWT != "" {
		sum := sha256.Sum256([]byte(envJWT))
		jwtSecret = sum[:]
	}

	masterKey := secrets.masterKey
	if envKey := os.Getenv("WOQU_MASTER_KEY"); envKey != "" {
		masterKey = deriveKey32(envKey)
	}

	return &Config{
		Port:             port,
		DataDir:          absDataDir,
		DBPath:           filepath.Join(absDataDir, "woqu.db"),
		UploadsDir:       uploadsDir,
		JWTSecret:        jwtSecret,
		MasterKey:        masterKey,
		InitialPassword:  os.Getenv("WOQU_INITIAL_PASSWORD"),
		DevMode:          parseBoolEnv("WOQU_DEV"),
		AllowPrivateClip: parseBoolEnv("WOQU_ALLOW_PRIVATE_CLIP"),
		TrustedProxies:   parseTrustedProxies(os.Getenv("WOQU_TRUSTED_PROXIES")),
		AllowedOrigins:   parseAllowedOrigins(os.Getenv("WOQU_ALLOWED_ORIGINS")),
	}, nil
}

// IsTrustedProxy reports whether remoteAddr belongs to one of the configured TrustedProxies.
func (c *Config) IsTrustedProxy(remoteAddr string) bool {
	if c == nil || len(c.TrustedProxies) == 0 {
		return false
	}
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, pfx := range c.TrustedProxies {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

// IsAllowedOrigin checks whether origin is permitted by WOQU_ALLOWED_ORIGINS or DevMode localhost rules.
func (c *Config) IsAllowedOrigin(origin string) bool {
	norm := normalizeOrigin(origin)
	if norm == "" {
		return false
	}
	if c != nil {
		for _, allowed := range c.AllowedOrigins {
			if norm == allowed {
				return true
			}
		}
		if c.DevMode && isLocalDevOrigin(norm) {
			return true
		}
	}
	return false
}

func isLocalDevOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func normalizeOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func parseTrustedProxies(raw string) []netip.Prefix {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var prefixes []netip.Prefix
	for _, item := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(item)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if pfx, err := netip.ParsePrefix(entry); err == nil {
				prefixes = append(prefixes, pfx.Masked())
			}
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			addr = addr.Unmap()
			bits := 32
			if addr.Is6() {
				bits = 128
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits))
		}
	}
	return prefixes
}

func parseAllowedOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, item := range strings.Split(raw, ",") {
		norm := normalizeOrigin(item)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

type rawSecrets struct {
	jwtSecret []byte
	masterKey []byte
}

func loadOrCreateSecrets(path string) (*rawSecrets, error) {
	if data, err := os.ReadFile(path); err == nil {
		var p persistedSecrets
		if err := json.Unmarshal(data, &p); err == nil {
			jwtBytes, err1 := hex.DecodeString(p.JWTSecretHex)
			keyBytes, err2 := hex.DecodeString(p.MasterKeyHex)
			if err1 == nil && err2 == nil && len(jwtBytes) >= 32 && len(keyBytes) == 32 {
				return &rawSecrets{
					jwtSecret: jwtBytes,
					masterKey: keyBytes,
				}, nil
			}
		}
	}

	jwtBytes := make([]byte, 32)
	if _, err := rand.Read(jwtBytes); err != nil {
		return nil, err
	}
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		return nil, err
	}

	p := persistedSecrets{
		JWTSecretHex: hex.EncodeToString(jwtBytes),
		MasterKeyHex: hex.EncodeToString(keyBytes),
	}
	encoded, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return nil, err
	}
	return &rawSecrets{
		jwtSecret: jwtBytes,
		masterKey: keyBytes,
	}, nil
}

func deriveKey32(input string) []byte {
	trimmed := strings.TrimSpace(input)
	if len(trimmed) == 64 {
		if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == 32 {
			return decoded
		}
	}
	sum := sha256.Sum256([]byte(trimmed))
	return sum[:]
}

func parseBoolEnv(name string) bool {
	val := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return val == "1" || val == "true" || val == "yes"
}
