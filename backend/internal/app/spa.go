package app

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/company/projectsystem/internal/httpx"
)

// spaHandler serves the built single-page web app from dir, for single-container deployments (e.g. Render).
// Real files are served as-is; any other path falls back to index.html so client-side routes such as
// /projects/123/gantt and /share work on refresh. Unknown /api/ paths still return a JSON 404.
//
// filesOrigin is the object-storage origin that signed image URLs point at (allowed in img-src). The headers set
// here deliberately replace the strict API defaults (default-src 'none', no-store) that the global middleware sets.
func spaHandler(dir, filesOrigin string, hsts bool) http.Handler {
	imgSrc := "'self' data:"
	if filesOrigin != "" {
		imgSrc += " " + filesOrigin
	}
	csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src " + imgSrc +
		"; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	index := filepath.Join(dir, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			httpx.WriteError(w, r, httpx.NotFound("Endpoint"))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		file := index
		immutable := false
		if clean := path.Clean("/" + r.URL.Path); clean != "/" {
			candidate := filepath.Join(dir, filepath.FromSlash(clean)) // Clean on a rooted path prevents ../ escapes
			if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
				file = candidate
				immutable = strings.HasPrefix(clean, "/assets/") // Vite emits content-hashed names here
			}
		}

		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if hsts {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if immutable {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-store") // index.html must never be cached so deploys take effect immediately
		}

		f, err := os.Open(file)
		if err != nil {
			http.Error(w, "web app not built", http.StatusServiceUnavailable)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			http.Error(w, "web app not available", http.StatusServiceUnavailable)
			return
		}
		http.ServeContent(w, r, filepath.Base(file), st.ModTime(), f)
	})
}
