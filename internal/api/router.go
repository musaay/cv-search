package api

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"os"
	"strings"

	httpSwagger "github.com/swaggo/http-swagger"

	"cv-search/internal/hrauth"
)

// corsMiddleware adds CORS headers to every response.
// Allowed origins are read from the CORS_ORIGINS env variable as a comma-separated list.
// Examples:
//
//	CORS_ORIGINS=*                                          → allow all (dev default)
//	CORS_ORIGINS=https://app.example.com                   → single origin
//	CORS_ORIGINS=https://app.example.com,https://admin.example.com → multiple origins
func corsMiddleware(next http.Handler) http.Handler {
	raw := os.Getenv("CORS_ORIGINS")
	if raw == "" {
		raw = "*"
	}

	// Parse once at startup into a set for O(1) lookup.
	wildcard := false
	allowedSet := make(map[string]struct{})
	for _, o := range strings.Split(raw, ",") {
		o = strings.TrimSpace(o)
		if o == "*" {
			wildcard = true
			break
		}
		allowedSet[strings.ToLower(o)] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		if wildcard {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if origin != "" {
			if _, ok := allowedSet[strings.ToLower(origin)]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
		}

		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, X-API-Key")
		w.Header().Set("Access-Control-Max-Age", "86400")

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// cvAllowedRoles are the HR roles that see the "CV Yönetimi" menu in the
// Kartezya HR portal (capability canManageCV in kartezya-hr authz). Keep this
// list aligned with RoleCapabilities there.
var cvAllowedRoles = []string{hrauth.RoleAdmin, hrauth.RoleHR, hrauth.RoleTeamLeader}

// authConfig holds the credentials authMiddleware accepts.
type authConfig struct {
	// APIKey (APP_API_KEY) authorizes service-to-service calls.
	APIKey string
	// HRVerifier validates user tokens issued by the Kartezya HR backend.
	// Nil when HR_JWT_SECRET is not set.
	HRVerifier *hrauth.Verifier
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="cv-search"`)
	}
	w.WriteHeader(status)
	w.Write([]byte(`{"error":"` + msg + `"}`))
}

// authMiddleware protects every endpoint except /health and /swagger/.
// A request is allowed when it carries either
//
//	Authorization: Bearer <HR token>  — a valid Kartezya HR token whose roles
//	                                    include one of cvAllowedRoles (else 403)
//	X-API-Key: <APP_API_KEY>          — service-to-service key
//	                                    (also accepted as "Bearer <key>")
//
// If neither APP_API_KEY nor HR_JWT_SECRET is set, auth is disabled (local
// development) and a warning is logged at startup.
func authMiddleware(cfg authConfig, next http.Handler) http.Handler {
	if cfg.APIKey == "" && cfg.HRVerifier == nil {
		slog.Warn("APP_API_KEY and HR_JWT_SECRET are not set: auth is DISABLED, every endpoint is public")
		return next
	}
	if cfg.HRVerifier == nil {
		slog.Warn("HR_JWT_SECRET is not set: HR user tokens are not accepted, only APP_API_KEY")
	}
	expectedKey := []byte(cfg.APIKey)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || strings.HasPrefix(r.URL.Path, "/swagger/") {
			next.ServeHTTP(w, r)
			return
		}

		bearer := ""
		if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			bearer = strings.TrimSpace(v)
		}

		// HR user token.
		if cfg.HRVerifier != nil && hrauth.LooksLikeJWT(bearer) {
			claims, err := cfg.HRVerifier.Verify(bearer)
			if err != nil {
				writeAuthError(w, http.StatusUnauthorized, "unauthorized: invalid or expired token")
				return
			}
			if !claims.HasAnyRole(cvAllowedRoles...) {
				writeAuthError(w, http.StatusForbidden, "forbidden: insufficient role")
				return
			}
			next.ServeHTTP(w, r.WithContext(hrauth.WithClaims(r.Context(), claims)))
			return
		}

		// Service-to-service API key.
		key := r.Header.Get("X-API-Key")
		if key == "" {
			key = bearer
		}
		if cfg.APIKey != "" && key != "" && subtle.ConstantTimeCompare([]byte(key), expectedKey) == 1 {
			next.ServeHTTP(w, r)
			return
		}

		writeAuthError(w, http.StatusUnauthorized, "unauthorized: invalid or missing credentials")
	})
}

func NewRouter(a *API) http.Handler {
	mux := http.NewServeMux()

	// Swagger documentation - must be registered first
	mux.Handle("/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))

	// Health check (for Railway, k8s, etc.)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"healthy"}`))
	})

	// API endpoints
	mux.HandleFunc("/api/search", a.SearchHandler)

	// CV & Graph endpoints
	mux.HandleFunc("/api/cv/upload", a.CVUploadHandler)
	mux.HandleFunc("/api/cv/bulk-upload", a.BulkCVUploadHandler) // Bulk upload (up to 10 files)
	mux.HandleFunc("/api/cv/batch/", a.GetBatchStatusHandler)    // Batch status
	mux.HandleFunc("/api/cv/job/", a.GetJobStatusHandler)        // Job status endpoint
	mux.HandleFunc("/api/graph/stats", a.GetGraphStatsHandler)
	mux.HandleFunc("/api/graph/skills/popular", a.GetPopularSkillsHandler)

	// GraphRAG endpoints
	mux.HandleFunc("/api/graphrag/search", a.GraphRAGSearchHandler)
	mux.HandleFunc("/api/graphrag/embeddings/generate", a.GenerateEmbeddingsHandler)
	mux.HandleFunc("/api/graphrag/communities/detect", a.DetectCommunitiesHandler)

	// Hybrid Search endpoint (BM25 + Vector + Graph + LLM)
	mux.HandleFunc("/api/search/hybrid", a.HybridSearchHandler)

	// Candidate management + interview tracking
	mux.HandleFunc("GET /api/candidates", a.ListCandidatesHandler)
	mux.HandleFunc("GET /api/candidates/duplicates", a.GetDuplicateCandidatesHandler)
	mux.HandleFunc("POST /api/candidates/merge", a.MergeCandidatesHandler)
	mux.HandleFunc("GET /api/candidates/{id}", a.GetCandidateHandler)
	mux.HandleFunc("GET /api/candidates/{id}/similar", a.SimilarCandidatesHandler)
	mux.HandleFunc("GET /api/candidates/{id}/cv", a.GetCandidateCVHandler)
	mux.HandleFunc("GET /api/candidates/{id}/cv.pdf", a.GetCandidateCVPDFHandler)
	mux.HandleFunc("POST /api/candidates/{id}/interviews", a.CreateInterviewHandler)
	mux.HandleFunc("PUT /api/candidates/{id}/interviews/{iid}", a.UpdateInterviewHandler)
	mux.HandleFunc("DELETE /api/candidates/{id}/interviews/{iid}", a.DeleteInterviewHandler)

	// Autocomplete + popular queries
	mux.HandleFunc("GET /api/search/suggest", a.SuggestHandler)
	mux.HandleFunc("GET /api/search/popular-queries", a.PopularQueriesHandler)

	auth := authConfig{APIKey: a.cfg.AppAPIKey}
	if a.cfg.HRJWTSecret != "" {
		auth.HRVerifier = hrauth.NewVerifier(a.cfg.HRJWTSecret, a.cfg.HRJWTIssuer)
	}
	return corsMiddleware(authMiddleware(auth, mux))
}
