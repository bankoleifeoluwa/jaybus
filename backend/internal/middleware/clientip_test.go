package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPUsesTrustedHopsFromTheRight(t *testing.T) {
	cases := []struct {
		name   string
		xff    string
		remote string
		hops   int
		want   string
	}{
		{"no proxy trusted: socket address, header ignored", "9.9.9.9", "10.0.0.5:4000", 0, "10.0.0.5"},
		{"one hop: last entry is the client as seen by our proxy", "203.0.113.7", "10.0.0.5:4000", 1, "203.0.113.7"},
		{"one hop: spoofed leftmost entry is ignored", "6.6.6.6, 203.0.113.7", "10.0.0.5:4000", 1, "203.0.113.7"},
		{"two hops (e.g. CDN then load balancer)", "203.0.113.7, 172.70.1.1", "10.0.0.5:4000", 2, "203.0.113.7"},
		{"two hops: spoofed entry to the left is ignored", "6.6.6.6, 203.0.113.7, 172.70.1.1", "10.0.0.5:4000", 2, "203.0.113.7"},
		{"shorter chain than hops falls back to the first entry", "203.0.113.7", "10.0.0.5:4000", 3, "203.0.113.7"},
		{"trusted but no header: socket address", "", "10.0.0.5:4000", 1, "10.0.0.5"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientIP(r, c.hops); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
