package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthMiddleware(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := authMiddleware("secret", ok)

	cases := []struct {
		name   string
		path   string
		header map[string]string
		want   int
	}{
		{"health is public", "/health", nil, 200},
		{"swagger is public", "/swagger/index.html", nil, 200},
		{"missing key", "/api/candidates", nil, 401},
		{"wrong key", "/api/candidates", map[string]string{"X-API-Key": "nope"}, 401},
		{"x-api-key", "/api/candidates", map[string]string{"X-API-Key": "secret"}, 200},
		{"bearer", "/api/candidates", map[string]string{"Authorization": "Bearer secret"}, 200},
		{"wrong bearer", "/api/candidates", map[string]string{"Authorization": "Bearer nope"}, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, c.path, nil)
			for k, v := range c.header {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("got %d, want %d", rec.Code, c.want)
			}
		})
	}

	t.Run("empty key disables auth", func(t *testing.T) {
		rec := httptest.NewRecorder()
		authMiddleware("", ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/candidates", nil))
		if rec.Code != 200 {
			t.Fatalf("got %d, want 200", rec.Code)
		}
	})
}

func TestCORSPreflightSkipsAuth(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := corsMiddleware(authMiddleware("secret", ok))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/candidates", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight got %d, want 204", rec.Code)
	}
}
