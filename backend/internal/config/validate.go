package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// weakSecrets are placeholder values that must never reach production.
var weakSecrets = map[string]bool{"": true, "change-me": true, "changeme": true, "password": true, "secret": true}

// Validate refuses a production configuration that would run insecurely or
// break at the first request, listing every problem at once. Development and
// test environments are only checked for values that cannot work anywhere.
func (c Config) Validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf("config: "+format, a...)) }

	for _, p := range c.TrustedProxies {
		if _, _, err := net.ParseCIDR(p); err != nil && net.ParseIP(p) == nil {
			bad("TRUSTED_PROXIES entry %q is not an IP or CIDR", p)
		}
	}
	if c.Env != "production" {
		return errors.Join(errs...)
	}

	if weakSecrets[strings.ToLower(c.DB.Password)] {
		bad("DB_PASSWORD must be set to a real password in production")
	}
	if len(c.MpesaCredKey) < 32 {
		bad("ENCRYPTION_KEY (or MPESA_CRED_KEY) must be at least 32 characters in production - generate one with: openssl rand -base64 32")
	}
	if len(c.EtimsKey) < 32 {
		bad("ENCRYPTION_KEY must be at least 32 characters in production (it protects KRA eTIMS keys)")
	}
	if c.EtimsBaseURL != "" {
		if u, err := url.Parse(c.EtimsBaseURL); err != nil || u.Scheme != "https" || u.Host == "" {
			bad("ETIMS_BASE_URL must be an https:// URL in production (got %q)", c.EtimsBaseURL)
		}
	}
	for name, raw := range map[string]string{
		"PUBLIC_BASE_URL": c.PublicBaseURL, "WEB_APP_URL": c.WebAppURL, "PLATFORM_APP_URL": c.PlatformAppURL,
	} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			bad("%s must be an https:// URL in production (got %q)", name, raw)
		} else if h := u.Hostname(); h == "localhost" || h == "127.0.0.1" {
			bad("%s points at %s in production", name, h)
		}
	}
	for _, o := range c.HTTP.AllowedOrigins {
		if o == "*" {
			bad("CORS_ALLOWED_ORIGINS must list the app origins, not *")
		}
	}
	if c.Log.Level == "debug" {
		bad("LOG_LEVEL=debug in production logs request details - use info")
	}
	if c.Auth.Argon2MemoryKB < 19*1024 || c.Auth.Argon2Iterations < 2 {
		bad("ARGON2_* work factors are below the safe minimum (19 MiB, 2 iterations)")
	}
	return errors.Join(errs...)
}
