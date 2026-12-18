// Package middleware provides HTTP middleware: logging, security headers, CORS, rate limiting, auth and CSRF.
package middleware

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/service"
)

type ctxKey int

const (
	actorKey ctxKey = iota
	portalKey
	ipKey
	requestIDKey
)

const (
	SessionCookie = "pms_session"
	CSRFCookie    = "pms_csrf"
	PortalCookie  = "pms_portal"
	CSRFHeader    = "X-CSRF-Token"
	PortalHeader  = "X-Portal-Request"
)

func ActorFrom(ctx context.Context) (models.Actor, bool) {
	a, ok := ctx.Value(actorKey).(models.Actor)
	return a, ok
}

func PortalFrom(ctx context.Context) (*service.PortalContext, bool) {
	p, ok := ctx.Value(portalKey).(*service.PortalContext)
	return p, ok
}

func IPFrom(ctx context.Context) string {
	s, _ := ctx.Value(ipKey).(string)
	return s
}

// ---------------------------------------------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = 200
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Base sets request ID and client IP, recovers panics and logs each request.
// trustedHops is the number of trusted proxies in front of the server (0 = trust none, use the socket address).
func Base(log *slog.Logger, trustedHops int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rid := r.Header.Get("X-Request-ID")
			if rid == "" || len(rid) > 64 {
				rid = uuid.NewString()
			}
			ip := clientIP(r, trustedHops)
			ctx := context.WithValue(context.WithValue(r.Context(), requestIDKey, rid), ipKey, ip)
			w.Header().Set("X-Request-ID", rid)
			rec := &statusRecorder{ResponseWriter: w}
			defer func() {
				if p := recover(); p != nil {
					log.Error("panic", "panic", p, "stack", string(debug.Stack()), "request_id", rid)
					httpx.WriteError(rec, r, httpx.NewError(500, "INTERNAL", "An unexpected error occurred"))
				}
				if r.URL.Path != "/healthz" {
					log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "bytes", rec.bytes,
						"duration_ms", time.Since(start).Milliseconds(), "ip", ip, "request_id", rid)
				}
			}()
			next.ServeHTTP(rec, r.WithContext(ctx))
		})
	}
}

// clientIP returns the caller's address. Each trusted proxy appends the address it saw to X-Forwarded-For, so the
// client is the Nth entry from the right (N = trustedHops). Entries further left are client-controlled and ignored.
func clientIP(r *http.Request, trustedHops int) string {
	if trustedHops > 0 {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			i := len(parts) - trustedHops
			if i < 0 {
				i = 0
			}
			if ip := strings.TrimSpace(parts[i]); ip != "" {
				return ip
			}
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return strings.TrimSpace(xr)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// SecurityHeaders sets defensive headers on API responses.
func SecurityHeaders(hsts bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			h.Set("Cache-Control", "no-store")
			if hsts {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORS allows credentialed requests only from configured origins.
func CORS(origins []string) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range origins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowed[origin] {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
				h.Add("Vary", "Origin")
				if r.Method == http.MethodOptions {
					h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					h.Set("Access-Control-Allow-Headers", "Content-Type, "+CSRFHeader+", "+PortalHeader+", X-Request-ID")
					h.Set("Access-Control-Max-Age", "600")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			} else if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ---------------------------------------------------------------------------
// Rate limiting (per client IP, in-process token buckets)
// ---------------------------------------------------------------------------

type RateLimiter struct {
	mu      sync.Mutex
	clients map[string]*visitor
	r       rate.Limit
	burst   int
}

type visitor struct {
	lim  *rate.Limiter
	seen time.Time
}

func NewRateLimiter(perMinute float64, burst int) *RateLimiter {
	rl := &RateLimiter{clients: map[string]*visitor{}, r: rate.Limit(perMinute / 60), burst: burst}
	go func() {
		for range time.Tick(5 * time.Minute) {
			rl.mu.Lock()
			for k, v := range rl.clients {
				if time.Since(v.seen) > 15*time.Minute {
					delete(rl.clients, k)
				}
			}
			rl.mu.Unlock()
		}
	}()
	return rl
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	v, ok := rl.clients[key]
	if !ok {
		v = &visitor{lim: rate.NewLimiter(rl.r, rl.burst)}
		rl.clients[key] = v
	}
	v.seen = time.Now()
	rl.mu.Unlock()
	return v.lim.Allow()
}

func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rl.Allow(IPFrom(r.Context())) {
			w.Header().Set("Retry-After", "60")
			httpx.WriteError(w, r, httpx.NewError(http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Please slow down."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// Employee authentication and CSRF
// ---------------------------------------------------------------------------

func RequireAuth(auth *service.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(SessionCookie)
			if err != nil {
				httpx.WriteError(w, r, httpx.ErrUnauthorized)
				return
			}
			u, err := auth.Authenticate(r.Context(), c.Value)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			ctx := context.WithValue(r.Context(), actorKey, models.Actor{ID: u.ID, Name: u.FullName, Role: u.Role})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func isSafe(m string) bool { return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions }

// CSRF enforces the double-submit token on state-changing requests.
func CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isSafe(r.Method) {
			c, err := r.Cookie(CSRFCookie)
			h := r.Header.Get(CSRFHeader)
			if err != nil || c.Value == "" || h == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(h)) != 1 {
				httpx.WriteError(w, r, httpx.NewError(http.StatusForbidden, "CSRF_FAILED", "Missing or invalid CSRF token. Reload the page and try again."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequirePortal authenticates the client portal session cookie.
func RequirePortal(portal *service.PortalService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isSafe(r.Method) && r.Header.Get(PortalHeader) != "1" {
				httpx.WriteError(w, r, httpx.NewError(http.StatusForbidden, "CSRF_FAILED", "Missing portal request header"))
				return
			}
			c, err := r.Cookie(PortalCookie)
			token := ""
			if err == nil {
				token = c.Value
			}
			pc, err := portal.Authenticate(r.Context(), token)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			pc.IP, pc.UA = IPFrom(r.Context()), r.UserAgent()
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), portalKey, pc)))
		})
	}
}
