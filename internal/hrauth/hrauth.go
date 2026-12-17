// Package hrauth verifies access tokens issued by the Kartezya HR backend
// (kartezya-hr). The HR backend signs tokens with HS256 using its JWT_SECRET
// and puts the user's role names in the "roles" claim; this package checks the
// signature, the expiry and the roles, using only the standard library.
package hrauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Role names, as stored by the HR backend (domain.Role*).
const (
	RoleAdmin      = "ADMIN"
	RoleHR         = "HR"
	RoleFinancial  = "FINANCIAL"
	RoleTeamLeader = "TEAM_LEADER"
	RoleEmployee   = "EMPLOYEE"
)

var (
	ErrMalformed    = errors.New("malformed token")
	ErrBadAlgorithm = errors.New("unexpected signing algorithm")
	ErrBadSignature = errors.New("invalid token signature")
	ErrExpired      = errors.New("token expired")
	ErrNotYetValid  = errors.New("token not valid yet")
	ErrBadIssuer    = errors.New("unexpected token issuer")
)

// Claims mirrors service.Claims in kartezya-hr.
type Claims struct {
	UserID    uint     `json:"user_id"`
	Email     string   `json:"email"`
	Roles     []string `json:"roles"`
	Issuer    string   `json:"iss,omitempty"`
	ExpiresAt *int64   `json:"exp,omitempty"`
	NotBefore *int64   `json:"nbf,omitempty"`
	IssuedAt  *int64   `json:"iat,omitempty"`
}

// HasAnyRole reports whether the claims contain at least one of the roles.
func (c *Claims) HasAnyRole(roles ...string) bool {
	for _, have := range c.Roles {
		have = strings.TrimSpace(have)
		for _, want := range roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// Verifier validates HR tokens.
type Verifier struct {
	secret []byte
	issuer string // optional; checked only when non-empty
	now    func() time.Time
	leeway time.Duration
}

// NewVerifier returns a verifier for tokens signed with secret (the HR
// backend's JWT_SECRET). If issuer is non-empty, the "iss" claim must match it.
func NewVerifier(secret, issuer string) *Verifier {
	return &Verifier{
		secret: []byte(secret),
		issuer: issuer,
		now:    time.Now,
		leeway: 30 * time.Second,
	}
}

// LooksLikeJWT reports whether s has the three dot-separated parts of a JWT.
func LooksLikeJWT(s string) bool {
	return strings.Count(s, ".") == 2
}

// Verify checks the token and returns its claims.
func (v *Verifier) Verify(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrMalformed
	}

	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrMalformed
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, ErrMalformed
	}
	if header.Alg != "HS256" {
		return nil, ErrBadAlgorithm
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformed
	}
	mac := hmac.New(sha256.New, v.secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, ErrBadSignature
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformed
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, ErrMalformed
	}

	now := v.now()
	// The HR backend always sets exp; a token without one is rejected.
	if claims.ExpiresAt == nil || now.After(time.Unix(*claims.ExpiresAt, 0).Add(v.leeway)) {
		return nil, ErrExpired
	}
	if claims.NotBefore != nil && now.Add(v.leeway).Before(time.Unix(*claims.NotBefore, 0)) {
		return nil, ErrNotYetValid
	}
	if v.issuer != "" && claims.Issuer != v.issuer {
		return nil, ErrBadIssuer
	}
	return &claims, nil
}

type ctxKey struct{}

// WithClaims stores claims in ctx.
func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext returns the claims stored by WithClaims, if any.
func FromContext(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(ctxKey{}).(*Claims)
	return c, ok
}
