package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSPA(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>APP-SHELL</html>"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "assets", "app-abc123.js"), []byte("console.log(1)"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644))
	// A secret next to the web root must never be reachable through path tricks.
	must(os.WriteFile(filepath.Join(filepath.Dir(dir), "secret-"+filepath.Base(dir)+".txt"), []byte("TOP-SECRET"), 0o644))
	return spaHandler(dir, "https://files.example.com", true)
}

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestSPAServesAppAndFallsBackForClientRoutes(t *testing.T) {
	h := newSPA(t)
	for _, p := range []string{"/", "/projects/123/gantt", "/share", "/portal/timeline", "/login"} {
		rec := get(h, "GET", p)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "APP-SHELL") {
			t.Fatalf("%s should serve the app shell, got %d %q", p, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: index.html must not be cached, got %q", p, rec.Header().Get("Cache-Control"))
		}
	}
}

func TestSPAAssetsAreCachedAndHeadersAreSecure(t *testing.T) {
	h := newSPA(t)
	rec := get(h, "GET", "/assets/app-abc123.js")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Fatalf("asset: %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("hashed assets should be cached long-term: %q", rec.Header().Get("Cache-Control"))
	}
	if get(h, "GET", "/favicon.svg").Header().Get("Cache-Control") != "no-store" {
		t.Fatal("non-hashed files must not be cached long-term")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "img-src 'self' data: https://files.example.com", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP missing %q: %s", want, csp)
		}
	}
	if rec.Header().Get("Strict-Transport-Security") == "" || rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers missing")
	}
}

func TestSPAUnknownAPIPathsReturnJSON404NotTheApp(t *testing.T) {
	h := newSPA(t)
	for _, p := range []string{"/api/v1/does-not-exist", "/api/anything", "/api"} {
		rec := get(h, "GET", p)
		if rec.Code != 404 || strings.Contains(rec.Body.String(), "APP-SHELL") || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s: expected JSON 404, got %d %q (%s)", p, rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
		}
	}
}

func TestSPARejectsPathTraversalAndWrites(t *testing.T) {
	h := newSPA(t)
	for _, p := range []string{"/../secret.txt", "/%2e%2e/secret.txt", "/assets/../../secret.txt", "/..%2f..%2fetc/passwd"} {
		rec := get(h, "GET", p)
		if strings.Contains(rec.Body.String(), "TOP-SECRET") || strings.Contains(rec.Body.String(), "root:") {
			t.Fatalf("%s leaked a file outside the web root", p)
		}
	}
	if rec := get(h, "POST", "/projects"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST to a web route: %d", rec.Code)
	}
	if rec := get(h, "HEAD", "/"); rec.Code != 200 {
		t.Fatalf("HEAD: %d", rec.Code)
	}
}
