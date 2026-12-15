package config

import (
	"strings"
	"testing"
)

func prodConfig() Config {
	return Config{
		Env: "production", PublicBaseURL: "https://api.example.co.ke",
		WebAppURL: "https://app.example.co.ke", PlatformAppURL: "https://admin.example.co.ke",
		DB:           DBConfig{Password: "a-real-db-password"},
		MpesaCredKey: strings.Repeat("k", 44), EtimsKey: strings.Repeat("k", 44),
		Log:  LogConfig{Level: "info"},
		Auth: AuthConfig{Argon2MemoryKB: 65536, Argon2Iterations: 3},
		HTTP: HTTPConfig{AllowedOrigins: []string{"https://app.example.co.ke"}},
	}
}

func TestValidateProduction(t *testing.T) {
	if err := prodConfig().Validate(); err != nil {
		t.Fatalf("good production config refused: %v", err)
	}
	c := prodConfig()
	c.DB.Password = "change-me"
	c.MpesaCredKey = ""
	c.PublicBaseURL = "http://localhost:8080"
	c.HTTP.AllowedOrigins = []string{"*"}
	c.TrustedProxies = []string{"not-an-ip"}
	err := c.Validate()
	if err == nil {
		t.Fatal("insecure production config accepted")
	}
	for _, want := range []string{"DB_PASSWORD", "ENCRYPTION_KEY", "PUBLIC_BASE_URL", "CORS_ALLOWED_ORIGINS", "TRUSTED_PROXIES"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %s in %v", want, err)
		}
	}
}

func TestValidateDevelopmentIsLenient(t *testing.T) {
	c := Config{Env: "development", TrustedProxies: []string{"10.0.0.0/8", "172.18.0.2"}}
	if err := c.Validate(); err != nil {
		t.Fatalf("dev config refused: %v", err)
	}
}
