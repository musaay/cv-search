package hrauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func sign(secret string, header, payload map[string]any) string {
	enc := base64.RawURLEncoding
	h, _ := json.Marshal(header)
	p, _ := json.Marshal(payload)
	unsigned := enc.EncodeToString(h) + "." + enc.EncodeToString(p)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsigned))
	return unsigned + "." + enc.EncodeToString(mac.Sum(nil))
}

func TestVerify(t *testing.T) {
	hs256 := map[string]any{"alg": "HS256", "typ": "JWT"}
	exp := time.Now().Add(time.Hour).Unix()
	good := map[string]any{"user_id": 3, "email": "a@b.c", "roles": []string{"HR"}, "exp": exp, "iss": "Kartezya HR"}

	v := NewVerifier("s3cret", "Kartezya HR")

	c, err := v.Verify(sign("s3cret", hs256, good))
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if c.UserID != 3 || !c.HasAnyRole("ADMIN", "HR") || c.HasAnyRole("ADMIN") {
		t.Fatalf("unexpected claims: %+v", c)
	}

	tests := []struct {
		name  string
		token string
		want  error
	}{
		{"garbage", "not-a-token", ErrMalformed},
		{"wrong secret", sign("other", hs256, good), ErrBadSignature},
		{"alg none", sign("s3cret", map[string]any{"alg": "none"}, good), ErrBadAlgorithm},
		{"alg HS512", sign("s3cret", map[string]any{"alg": "HS512"}, good), ErrBadAlgorithm},
		{"no exp", sign("s3cret", hs256, map[string]any{"roles": []string{"ADMIN"}}), ErrExpired},
		{"expired", sign("s3cret", hs256, map[string]any{"roles": []string{"ADMIN"}, "exp": time.Now().Add(-time.Hour).Unix(), "iss": "Kartezya HR"}), ErrExpired},
		{"not yet valid", sign("s3cret", hs256, map[string]any{"exp": exp, "nbf": time.Now().Add(time.Hour).Unix(), "iss": "Kartezya HR"}), ErrNotYetValid},
		{"wrong issuer", sign("s3cret", hs256, map[string]any{"exp": exp, "iss": "someone else"}), ErrBadIssuer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := v.Verify(tc.token); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}

	t.Run("tampered payload", func(t *testing.T) {
		tok := sign("s3cret", hs256, good)
		parts := strings.Split(tok, ".")
		forged, _ := json.Marshal(map[string]any{"user_id": 3, "roles": []string{"ADMIN"}, "exp": exp, "iss": "Kartezya HR"})
		parts[1] = base64.RawURLEncoding.EncodeToString(forged)
		if _, err := v.Verify(strings.Join(parts, ".")); !errors.Is(err, ErrBadSignature) {
			t.Fatalf("got %v, want ErrBadSignature", err)
		}
	})

	t.Run("issuer not checked when empty", func(t *testing.T) {
		if _, err := NewVerifier("s3cret", "").Verify(sign("s3cret", hs256, map[string]any{"exp": exp, "iss": "x"})); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
