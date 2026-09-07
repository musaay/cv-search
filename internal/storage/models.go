package storage

import "time"

// Candidate represents a scraped/stored candidate.
// Note: Keep this minimal for DB persistence; enrich elsewhere if needed.
type Candidate struct {
	Name               string   `json:"name"`
	Email              string   `json:"email"`
	Experience         string   `json:"experience"`
	Skills             []string `json:"skills"`
	Location           string   `json:"location"`
	ResumeURL          string   `json:"resume_url,omitempty"`
	ResumeFilePath     string   `json:"resume_file_path,omitempty"`
	ResumeDownloadedAt string   `json:"resume_downloaded_at,omitempty"`
}

// Interview represents a single interview session for a candidate.
// Multiple interviews can exist per candidate (different teams, dates, rounds).
type Interview struct {
	ID              int       `json:"id"`
	CandidateID     int       `json:"candidate_id"`
	InterviewDate   time.Time `json:"interview_date"`
	Team            string    `json:"team,omitempty"`
	InterviewerName string    `json:"interviewer_name,omitempty"`
	InterviewType   string    `json:"interview_type,omitempty"` // technical, hr, case_study, other
	Notes           string    `json:"notes,omitempty"`
	Outcome         string    `json:"outcome,omitempty"` // pre_interview, interview, decision_pending, hired, rejected_*, withdrawn, pending, reserved_*
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// InterviewSummary is a lightweight view of an interview for embedding in search results.
// Does not include raw notes to keep search responses lean.
type InterviewSummary struct {
	ID              int       `json:"id"`
	InterviewDate   time.Time `json:"interview_date"`
	Team            string    `json:"team,omitempty"`
	InterviewerName string    `json:"interviewer_name,omitempty"`
	InterviewType   string    `json:"interview_type,omitempty"`
	Outcome         string    `json:"outcome,omitempty"`
}

// CandidateDetail is a full candidate profile including all interviews.
type CandidateDetail struct {
	ID              int         `json:"id"`
	Name            string      `json:"name"`
	Email           string      `json:"email,omitempty"`
	Phone           string      `json:"phone,omitempty"`
	Location        string      `json:"location,omitempty"`
	GraphNodeID     *int        `json:"graph_node_id,omitempty"`
	CurrentPosition string      `json:"current_position,omitempty"` // from graph_nodes.properties
	Seniority       string      `json:"seniority,omitempty"`        // from graph_nodes.properties
	Interviews      []Interview `json:"interviews"`
	OriginalCVText  string      `json:"original_cv_text,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
}

// CandidateListItem is a lightweight row for the candidate list endpoint.
type CandidateListItem struct {
	ID              int       `json:"id"`
	Name            string    `json:"name"`
	Email           string    `json:"email,omitempty"`
	Phone           string    `json:"phone,omitempty"`
	CurrentPosition string    `json:"current_position,omitempty"` // from graph_nodes.properties
	Seniority       string    `json:"seniority,omitempty"`
	InterviewCount  int       `json:"interview_count"`
	LatestOutcome   string    `json:"latest_outcome,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// SuggestionResult is a single autocomplete suggestion for the search box.
type SuggestionResult struct {
	Text string `json:"text"`
	Type string `json:"type"` // skill | company | position
}

// SimilarCandidate is a lightweight result row returned by the similar-candidates endpoint.
type SimilarCandidate struct {
	CandidateID     int      `json:"candidate_id"`
	Name            string   `json:"name"`
	CurrentPosition string   `json:"current_position,omitempty"`
	Seniority       string   `json:"seniority,omitempty"`
	TopSkills       []string `json:"top_skills,omitempty"`
	Similarity      float64  `json:"similarity"`
}

// Criteria used to search for candidates.
type Criteria struct {
	Name     string   `json:"name"`
	Location string   `json:"location"`
	Skills   []string `json:"skills"`
}

// CVFileInfo represents metadata about an uploaded CV file
type CVFileInfo struct {
	ID          int64
	Filename    string
	FileSize    int64
	UploadedAt  time.Time
	CandidateID *int
}

// CVUploadJob represents an async CV processing job
type CVUploadJob struct {
	ID           int64
	CVFileID     int64
	Status       string // pending, processing, completed, failed
	ErrorMessage *string
	Progress     map[string]interface{}
	CreatedAt    time.Time
	StartedAt    *time.Time
	CompletedAt  *time.Time
	RetryCount   int
	MaxRetries   int
}

// ─── Candidate CV (structured profile for the preview popup / PDF) ───────────

// CandidateCVSummary is the headline block of a candidate CV.
type CandidateCVSummary struct {
	CurrentPosition      string   `json:"current_position,omitempty"`
	Seniority            string   `json:"seniority,omitempty"`
	TotalExperienceYears *float64 `json:"total_experience_years,omitempty"`
}

// CandidateCVSkill is a skill attached to the person node via HAS_SKILL.
type CandidateCVSkill struct {
	Name        string   `json:"name"`
	Proficiency string   `json:"proficiency,omitempty"`
	Years       *float64 `json:"years,omitempty"`
}

// CandidateCVExperience is a WORKS_AT / WORKED_AT edge to a company node.
type CandidateCVExperience struct {
	Company       string   `json:"company"`
	Position      string   `json:"position,omitempty"`
	StartYear     *int     `json:"start_year"`
	EndYear       *int     `json:"end_year"`
	IsCurrent     bool     `json:"is_current"`
	DurationYears *float64 `json:"duration_years,omitempty"`
}

// CandidateCVEducation is a GRADUATED_FROM / STUDIED_AT edge to an education node.
type CandidateCVEducation struct {
	Institution    string `json:"institution"`
	Degree         string `json:"degree,omitempty"`
	Field          string `json:"field,omitempty"`
	GraduationYear *int   `json:"graduation_year"`
}

// CandidateCVFile describes the source CV file (latest upload).
type CandidateCVFile struct {
	ID         int       `json:"id"`
	Filename   string    `json:"filename"`
	FileType   string    `json:"file_type"`
	UploadedAt time.Time `json:"uploaded_at"`
}

// CandidateCV is the full structured CV returned by GET /candidates/{id}/cv.
type CandidateCV struct {
	CandidateID     int                     `json:"candidate_id"`
	Name            string                  `json:"name"`
	Email           string                  `json:"email,omitempty"`
	Phone           string                  `json:"phone,omitempty"`
	Location        string                  `json:"location,omitempty"`
	Summary         CandidateCVSummary      `json:"summary"`
	LatestInterview *InterviewSummary       `json:"latest_interview,omitempty"`
	Interviews      []Interview             `json:"interviews"`
	Skills          []CandidateCVSkill      `json:"skills"`
	Experience      []CandidateCVExperience `json:"experience"`
	Education       []CandidateCVEducation  `json:"education"`
	Languages       []string                `json:"languages"`
	CVFile          *CandidateCVFile        `json:"cv_file,omitempty"`
	GeneratedAt     time.Time               `json:"generated_at"`
}
