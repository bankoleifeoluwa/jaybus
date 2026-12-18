package config

import "testing"

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for _, k := range []string{"PORT", "HTTP_ADDR", "SMTP_HOST", "PUBLIC_BASE_URL", "RENDER_EXTERNAL_URL", "APP_ENV", "COOKIE_SECURE", "S3_CREATE_BUCKET", "TRUST_PROXY_HOPS", "WEB_DIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("DATABASE_URL", "postgres://u:p@h/db")
	t.Setenv("SESSION_SECRET", "a-random-secret-that-is-long-enough-1234567890")
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestRenderDefaults(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "production", "PORT": "10000", "RENDER_EXTERNAL_URL": "https://projects.onrender.com"})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":10000" {
		t.Errorf("should bind the platform PORT, got %q", c.HTTPAddr)
	}
	if c.PublicBaseURL != "https://projects.onrender.com" {
		t.Errorf("public URL should default to RENDER_EXTERNAL_URL, got %q", c.PublicBaseURL)
	}
	if !c.CookieSecure || !c.S3CreateBucket || c.TrustProxyHops != 1 {
		t.Errorf("unexpected defaults: secure=%v createBucket=%v hops=%d", c.CookieSecure, c.S3CreateBucket, c.TrustProxyHops)
	}
}

func TestExplicitSettingsWinOverPlatformDefaults(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "production", "PORT": "10000", "HTTP_ADDR": ":9090", "RENDER_EXTERNAL_URL": "https://x.onrender.com",
		"PUBLIC_BASE_URL": "https://projects.company.com", "S3_CREATE_BUCKET": "false", "TRUST_PROXY_HOPS": "2"})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":9090" || c.PublicBaseURL != "https://projects.company.com" || c.S3CreateBucket || c.TrustProxyHops != 2 {
		t.Errorf("explicit settings must win: %+v", c)
	}
}

func TestProductionStillRejectsUnsafeSettings(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "production", "PUBLIC_BASE_URL": "http://insecure.example.com"})
	if _, err := Load(); err == nil {
		t.Error("an http public URL must be rejected in production")
	}
	setEnv(t, map[string]string{"APP_ENV": "production", "PUBLIC_BASE_URL": "https://ok.example.com", "SESSION_SECRET": "short"})
	if _, err := Load(); err == nil {
		t.Error("a short session secret must be rejected")
	}
}

func TestEmailIsOptionalAndOffUntilSMTPHostIsSet(t *testing.T) {
	setEnv(t, map[string]string{"APP_ENV": "production", "PUBLIC_BASE_URL": "https://ok.example.com", "SMTP_HOST": ""})
	c, err := Load()
	if err != nil {
		t.Fatalf("production must start without SMTP: %v", err)
	}
	if c.EmailEnabled() {
		t.Error("email must be disabled when SMTP_HOST is empty")
	}
	setEnv(t, map[string]string{"APP_ENV": "production", "PUBLIC_BASE_URL": "https://ok.example.com", "SMTP_HOST": "  "})
	if c, _ := Load(); c.EmailEnabled() {
		t.Error("a blank SMTP_HOST counts as not configured")
	}
	setEnv(t, map[string]string{"APP_ENV": "production", "PUBLIC_BASE_URL": "https://ok.example.com", "SMTP_HOST": "smtp.example.com"})
	if c, _ := Load(); !c.EmailEnabled() {
		t.Error("email must be enabled once SMTP_HOST is set")
	}
}
