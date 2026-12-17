package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cv-search/internal/hrauth"
)

const testHRSecret = "hr-test-secret"

// signHRToken builds a token the way kartezya-hr does (HS256, roles claim).
func signHRToken(t *testing.T, secret string, roles []string, exp time.Time) string {
	t.Helper()
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payload, _ := json.Marshal(map[string]any{
		"user_id": 7,
		"email":   "user@kartezya.com",
		"roles":   roles,
		"exp":     exp.Unix(),
		"iat":     time.Now().Unix(),
		"iss":     "Kartezya HR",
	})
	unsigned := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsigned))
	return unsigned + "." + enc.EncodeToString(mac.Sum(nil))
}

func TestAuthMiddleware(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := authMiddleware(authConfig{
		APIKey:     "secret",
		HRVerifier: hrauth.NewVerifier(testHRSecret, "Kartezya HR"),
	}, ok)

	future := time.Now().Add(time.Hour)
	bearer := func(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

	cases := []struct {
		name   string
		path   string
		header map[string]string
		want   int
	}{
		{"health is public", "/health", nil, 200},
		{"swagger is public", "/swagger/index.html", nil, 200},
		{"missing credentials", "/api/candidates", nil, 401},
		{"wrong key", "/api/candidates", map[string]string{"X-API-Key": "nope"}, 401},
		{"x-api-key", "/api/candidates", map[string]string{"X-API-Key": "secret"}, 200},
		{"bearer api key", "/api/candidates", bearer("secret"), 200},
		{"wrong bearer", "/api/candidates", bearer("nope"), 401},

		{"admin token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"ADMIN"}, future)), 200},
		{"hr token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"HR"}, future)), 200},
		{"team leader token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"EMPLOYEE", "TEAM_LEADER"}, future)), 200},
		{"employee token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"EMPLOYEE"}, future)), 403},
		{"financial token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"FINANCIAL"}, future)), 403},
		{"expired token", "/api/candidates", bearer(signHRToken(t, testHRSecret, []string{"ADMIN"}, time.Now().Add(-time.Hour))), 401},
		{"token with wrong secret", "/api/candidates", bearer(signHRToken(t, "other", []string{"ADMIN"}, future)), 401},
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

	t.Run("claims reach the handler", func(t *testing.T) {
		var got *hrauth.Claims
		h := authMiddleware(authConfig{HRVerifier: hrauth.NewVerifier(testHRSecret, "")},
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = hrauth.FromContext(r.Context()) }))
		req := httptest.NewRequest(http.MethodGet, "/api/candidates", nil)
		req.Header.Set("Authorization", "Bearer "+signHRToken(t, testHRSecret, []string{"HR"}, future))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got == nil || got.UserID != 7 || got.Email != "user@kartezya.com" {
			t.Fatalf("claims not in context: %+v", got)
		}
	})

	t.Run("token only mode rejects api keys", func(t *testing.T) {
		h := authMiddleware(authConfig{HRVerifier: hrauth.NewVerifier(testHRSecret, "")}, ok)
		req := httptest.NewRequest(http.MethodGet, "/api/candidates", nil)
		req.Header.Set("X-API-Key", "secret")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("got %d, want 401", rec.Code)
		}
	})

	t.Run("no credentials configured disables auth", func(t *testing.T) {
		rec := httptest.NewRecorder()
		authMiddleware(authConfig{}, ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/candidates", nil))
		if rec.Code != 200 {
			t.Fatalf("got %d, want 200", rec.Code)
		}
	})
}

func TestCORSPreflightSkipsAuth(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := corsMiddleware(authMiddleware(authConfig{APIKey: "secret"}, ok))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/api/candidates", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight got %d, want 204", rec.Code)
	}
}
