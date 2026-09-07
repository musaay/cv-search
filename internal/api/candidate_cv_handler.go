package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"cv-search/internal/cvpdf"
	"cv-search/internal/storage"
)

// GetCandidateCVHandler returns the structured CV of a candidate.
// @Summary Get candidate CV
// @Description Structured CV (summary, skills, experience, education, languages, interviews, source file) assembled from the knowledge graph.
// @Tags candidates
// @Produce json
// @Param id path int true "Candidate ID"
// @Success 200 {object} storage.CandidateCV
// @Failure 400 {string} string "invalid candidate id"
// @Failure 404 {string} string "candidate not found"
// @Router /candidates/{id}/cv [get]
func (a *API) GetCandidateCVHandler(w http.ResponseWriter, r *http.Request) {
	cv, ok := a.loadCandidateCV(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(cv)
}

// GetCandidateCVPDFHandler renders the structured CV as an A4 PDF download.
// @Summary Download candidate CV as PDF
// @Description Server-rendered PDF of the structured CV. Pass ?inline=1 to display in the browser instead of downloading.
// @Tags candidates
// @Produce application/pdf
// @Param id path int true "Candidate ID"
// @Param inline query bool false "Display inline instead of attachment"
// @Success 200 {file} file
// @Failure 400 {string} string "invalid candidate id"
// @Failure 404 {string} string "candidate not found"
// @Router /candidates/{id}/cv.pdf [get]
func (a *API) GetCandidateCVPDFHandler(w http.ResponseWriter, r *http.Request) {
	cv, ok := a.loadCandidateCV(w, r)
	if !ok {
		return
	}

	var buf bytes.Buffer
	if err := cvpdf.Render(cv, &buf); err != nil {
		slog.Error(fmt.Sprintf("[CandidateCV] PDF render for candidate %d failed: %v", cv.CandidateID, err))
		http.Error(w, "pdf render failed", http.StatusInternalServerError)
		return
	}

	disposition := "attachment"
	if v := r.URL.Query().Get("inline"); v == "1" || v == "true" {
		disposition = "inline"
	}
	filename := cvPDFFilename(cv.Name, cv.CandidateID)

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Length", fmt.Sprint(buf.Len()))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buf.Bytes())
}

// loadCandidateCV parses the id, loads the CV and writes the error response on
// failure. Returns ok=false when a response has already been written.
func (a *API) loadCandidateCV(w http.ResponseWriter, r *http.Request) (*storage.CandidateCV, bool) {
	id, err := parseCandidateID(r)
	if err != nil {
		http.Error(w, "invalid candidate id", http.StatusBadRequest)
		return nil, false
	}
	cv, err := a.db.GetCandidateCV(r.Context(), id)
	if err != nil {
		slog.Error(fmt.Sprintf("[CandidateCV] GetCandidateCV(%d) failed: %v", id, err))
		http.Error(w, "database error", http.StatusInternalServerError)
		return nil, false
	}
	if cv == nil {
		http.Error(w, "candidate not found", http.StatusNotFound)
		return nil, false
	}
	return cv, true
}

var nonFilenameChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// cvPDFFilename builds an ASCII-safe filename such as "Elif_Kaya_CV.pdf".
// Turkish letters are folded to ASCII so the header stays valid everywhere.
func cvPDFFilename(name string, id int) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	ascii, _, err := transform.String(t, strings.NewReplacer("ı", "i", "İ", "I").Replace(name))
	if err != nil {
		ascii = name
	}
	slug := strings.Trim(nonFilenameChars.ReplaceAllString(strings.TrimSpace(ascii), "_"), "_")
	if slug == "" {
		slug = fmt.Sprintf("aday_%d", id)
	}
	return slug + "_CV.pdf"
}
