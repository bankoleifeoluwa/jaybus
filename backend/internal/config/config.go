// Package config loads application configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env           string
	HTTPAddr      string
	DatabaseURL   string
	SessionSecret string
	CookieSecure  bool
	TrustProxy    bool
	// TrustProxyHops is how many trusted proxies append to X-Forwarded-For; the client IP is the Nth entry from the right.
	TrustProxyHops int
	// WebDir, when set, makes the server also serve the built web app (single-container deployments such as Render).
	WebDir          string
	CORSOrigins     []string
	PublicBaseURL   string
	MigrateOnStart  bool
	RunWorkers      bool
	MaxUploadBytes  int64
	EmployeeIdleTTL time.Duration
	EmployeeMaxTTL  time.Duration
	PortalTTL       time.Duration

	// Per-IP rate limits (requests per minute).
	RateAPI      int
	RateLogin    int
	RateExchange int

	S3Endpoint       string
	S3PublicEndpoint string
	S3AccessKey      string
	S3SecretKey      string
	S3Bucket         string
	S3UseSSL         bool
	S3CreateBucket   bool
	S3PublicUseSSL   bool
	S3Region         string

	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string

	// Optional first administrator, created at start-up only while no user exists (for hosts without a shell).
	BootstrapAdminEmail    string
	BootstrapAdminName     string
	BootstrapAdminPassword string
}

func (c *Config) IsProduction() bool { return c.Env == "production" }

// EmailEnabled reports whether outbound email is configured. Email is optional: without SMTP_HOST no emails are
// queued or sent; in-app notifications and the client portal keep working.
func (c *Config) EmailEnabled() bool { return strings.TrimSpace(c.SMTPHost) != "" }

// Load reads configuration from the environment and validates it.
func Load() (*Config, error) {
	env := get("APP_ENV", "development")
	// Hosting platforms such as Render tell the service which port to bind through PORT.
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
		if port := os.Getenv("PORT"); port != "" {
			addr = ":" + port
		}
	}
	c := &Config{
		Env:             env,
		HTTPAddr:        addr,
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		SessionSecret:   os.Getenv("SESSION_SECRET"),
		CookieSecure:    getBool("COOKIE_SECURE", env == "production"),
		TrustProxy:      getBool("TRUST_PROXY", false),
		TrustProxyHops:  getInt("TRUST_PROXY_HOPS", 1),
		WebDir:          os.Getenv("WEB_DIR"),
		CORSOrigins:     splitList(os.Getenv("CORS_ALLOWED_ORIGINS")),
		PublicBaseURL:   strings.TrimRight(get("PUBLIC_BASE_URL", get("RENDER_EXTERNAL_URL", "http://localhost:5173")), "/"),
		MigrateOnStart:  getBool("MIGRATE_ON_START", false),
		RunWorkers:      getBool("APP_RUN_WORKERS", true),
		MaxUploadBytes:  int64(getInt("MAX_UPLOAD_MB", 25)) * 1024 * 1024,
		EmployeeIdleTTL: time.Duration(getInt("SESSION_IDLE_HOURS", 12)) * time.Hour,
		EmployeeMaxTTL:  time.Duration(getInt("SESSION_MAX_DAYS", 7)) * 24 * time.Hour,
		PortalTTL:       time.Duration(getInt("PORTAL_SESSION_HOURS", 8)) * time.Hour,
		RateAPI:         getInt("RATE_LIMIT_API_PER_MIN", 600),
		RateLogin:       getInt("RATE_LIMIT_LOGIN_PER_MIN", 10),
		RateExchange:    getInt("RATE_LIMIT_EXCHANGE_PER_MIN", 20),

		S3Endpoint:       get("S3_ENDPOINT", "localhost:9000"),
		S3PublicEndpoint: os.Getenv("S3_PUBLIC_ENDPOINT"),
		S3AccessKey:      os.Getenv("S3_ACCESS_KEY"),
		S3SecretKey:      os.Getenv("S3_SECRET_KEY"),
		S3Bucket:         get("S3_BUCKET", "project-files"),
		S3UseSSL:         getBool("S3_USE_SSL", false),
		S3CreateBucket:   getBool("S3_CREATE_BUCKET", true),
		S3Region:         get("S3_REGION", "us-east-1"),

		SMTPHost:     os.Getenv("SMTP_HOST"),
		SMTPPort:     getInt("SMTP_PORT", 587),
		SMTPUsername: os.Getenv("SMTP_USERNAME"),
		SMTPPassword: os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:     get("SMTP_FROM", "projects@localhost"),

		BootstrapAdminEmail:    os.Getenv("BOOTSTRAP_ADMIN_EMAIL"),
		BootstrapAdminName:     get("BOOTSTRAP_ADMIN_NAME", "Administrator"),
		BootstrapAdminPassword: os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
	}
	if c.S3PublicEndpoint == "" {
		c.S3PublicEndpoint = c.S3Endpoint
	}
	c.S3PublicUseSSL = getBool("S3_PUBLIC_USE_SSL", c.S3UseSSL)
	return c, c.Validate()
}

// Validate checks that required settings exist and that secrets are not weak.
func (c *Config) Validate() error {
	var errs []string
	if c.DatabaseURL == "" {
		errs = append(errs, "DATABASE_URL is required")
	}
	if len(c.SessionSecret) < 32 {
		errs = append(errs, "SESSION_SECRET must be at least 32 characters")
	}
	if c.IsProduction() {
		if !c.CookieSecure {
			errs = append(errs, "COOKIE_SECURE must be true in production")
		}
		if strings.Contains(c.SessionSecret, "change-me") || strings.Contains(c.SessionSecret, "dev-only") {
			errs = append(errs, "SESSION_SECRET looks like a development placeholder")
		}
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			errs = append(errs, "PUBLIC_BASE_URL must use https in production")
		}
	}
	if c.MaxUploadBytes <= 0 {
		errs = append(errs, "MAX_UPLOAD_MB must be positive")
	}
	if len(errs) > 0 {
		return errors.New("invalid configuration: " + strings.Join(errs, "; "))
	}
	return nil
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		panic(fmt.Sprintf("config: %s must be a boolean", key))
	}
	return b
}

func getInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		panic(fmt.Sprintf("config: %s must be an integer", key))
	}
	return n
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
