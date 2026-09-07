package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Fallback extractors used when the candidates row has no email/phone but the
// parsed CV text does. Compiled once.
var (
	cvEmailRegex = regexp.MustCompile(`[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`)
	cvPhoneRegex = regexp.MustCompile(`(?:(?:\+?90|0)\s*)?5\d{2}[-\s]?\d{3}[-\s]?\d{4}`)
)

// GetCandidateCV assembles the structured CV for one candidate from the
// candidates row, the person graph node and its edges, cv_entities and the
// latest cv_files row. Returns (nil, nil) when the candidate does not exist.
func (db *DB) GetCandidateCV(ctx context.Context, candidateID int) (*CandidateCV, error) {
	db.connection.ExecContext(ctx, "DEALLOCATE ALL")

	cv := &CandidateCV{
		CandidateID: candidateID,
		Interviews:  []Interview{},
		Skills:      []CandidateCVSkill{},
		Experience:  []CandidateCVExperience{},
		Education:   []CandidateCVEducation{},
		Languages:   []string{},
		GeneratedAt: time.Now().UTC(),
	}

	// 1. Candidate row + person node summary
	var (
		email, phone, location sql.NullString
		graphNodeID            sql.NullInt64
		totalExpRaw            []byte
	)
	err := db.connection.QueryRowContext(ctx, `
		SELECT
			c.name, c.email, c.phone, c.location, c.graph_node_id,
			COALESCE(gn.properties->>'current_position', ''),
			COALESCE(gn.properties->>'seniority', ''),
			gn.properties->'total_experience_years'
		FROM candidates c
		LEFT JOIN graph_nodes gn ON gn.id = c.graph_node_id
		WHERE c.id = $1
	`, candidateID).Scan(
		&cv.Name, &email, &phone, &location, &graphNodeID,
		&cv.Summary.CurrentPosition, &cv.Summary.Seniority, &totalExpRaw,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get candidate cv: %w", err)
	}
	cv.Email = email.String
	cv.Phone = phone.String
	cv.Location = location.String
	cv.Summary.TotalExperienceYears = jsonToFloat(totalExpRaw)

	// 2. Latest CV file (+ fallback contact extraction from parsed text)
	var (
		f          CandidateCVFile
		parsedText sql.NullString
	)
	errFile := db.connection.QueryRowContext(ctx, `
		SELECT id, filename, file_type, uploaded_at, parsed_text
		FROM cv_files
		WHERE candidate_id = $1
		ORDER BY uploaded_at DESC NULLS LAST, id DESC
		LIMIT 1
	`, candidateID).Scan(&f.ID, &f.Filename, &f.FileType, &f.UploadedAt, &parsedText)
	if errFile == nil {
		cv.CVFile = &f
		if parsedText.Valid {
			if cv.Email == "" {
				cv.Email = cvEmailRegex.FindString(parsedText.String)
			}
			if cv.Phone == "" {
				cv.Phone = cvPhoneRegex.FindString(parsedText.String)
			}
		}
	} else if errFile != sql.ErrNoRows {
		return nil, fmt.Errorf("get candidate cv file: %w", errFile)
	}

	// 3. Graph edges: skills, experience, education
	if graphNodeID.Valid {
		if err := db.loadCandidateCVEdges(ctx, int(graphNodeID.Int64), cv); err != nil {
			return nil, err
		}
	}

	// 4. Languages (and location fallback) from cv_entities across all of the candidate's files
	rows, err := db.connection.QueryContext(ctx, `
		SELECT DISTINCT ON (LOWER(e.entity_value)) e.entity_type, e.entity_value
		FROM cv_entities e
		JOIN cv_files cf ON cf.id = e.cv_file_id
		WHERE cf.candidate_id = $1 AND e.entity_type IN ('language', 'location')
		ORDER BY LOWER(e.entity_value), e.confidence DESC
	`, candidateID)
	if err != nil {
		return nil, fmt.Errorf("get candidate cv entities: %w", err)
	}
	for rows.Next() {
		var typ, val string
		if err := rows.Scan(&typ, &val); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan candidate cv entity: %w", err)
		}
		switch typ {
		case "language":
			cv.Languages = append(cv.Languages, val)
		case "location":
			if cv.Location == "" {
				cv.Location = val
			}
		}
	}
	rows.Close()
	sort.Strings(cv.Languages)

	// 5. Interviews (already ordered newest first)
	interviews, err := db.getInterviewsByCandidate(ctx, candidateID)
	if err != nil {
		return nil, err
	}
	if interviews != nil {
		cv.Interviews = interviews
	}
	if len(cv.Interviews) > 0 {
		iv := cv.Interviews[0]
		cv.LatestInterview = &InterviewSummary{
			ID:              iv.ID,
			InterviewDate:   iv.InterviewDate,
			Team:            iv.Team,
			InterviewerName: iv.InterviewerName,
			InterviewType:   iv.InterviewType,
			Outcome:         iv.Outcome,
		}
	}

	return cv, nil
}

// loadCandidateCVEdges walks the person node's outgoing edges once and fills
// skills / experience / education on cv.
func (db *DB) loadCandidateCVEdges(ctx context.Context, personNodeID int, cv *CandidateCV) error {
	rows, err := db.connection.QueryContext(ctx, `
		SELECT ge.edge_type, COALESCE(ge.properties, '{}'::jsonb), tn.node_type, COALESCE(tn.properties, '{}'::jsonb)
		FROM graph_edges ge
		JOIN graph_nodes tn ON tn.id = ge.target_node_id
		WHERE ge.source_node_id = $1
		  AND ge.edge_type IN ('HAS_SKILL', 'WORKS_AT', 'WORKED_AT', 'GRADUATED_FROM', 'STUDIED_AT')
	`, personNodeID)
	if err != nil {
		return fmt.Errorf("get candidate cv edges: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var edgeType, nodeType string
		var edgeRaw, nodeRaw []byte
		if err := rows.Scan(&edgeType, &edgeRaw, &nodeType, &nodeRaw); err != nil {
			return fmt.Errorf("scan candidate cv edge: %w", err)
		}
		var ep, np map[string]json.RawMessage
		_ = json.Unmarshal(edgeRaw, &ep)
		_ = json.Unmarshal(nodeRaw, &np)

		switch edgeType {
		case "HAS_SKILL":
			name := jsonToString(np["name"])
			if name == "" {
				continue
			}
			cv.Skills = append(cv.Skills, CandidateCVSkill{
				Name:        name,
				Proficiency: jsonToString(ep["proficiency"]),
				Years:       jsonToFloat(ep["years_of_experience"]),
			})
		case "WORKS_AT", "WORKED_AT":
			company := jsonToString(np["name"])
			if company == "" {
				continue
			}
			cv.Experience = append(cv.Experience, CandidateCVExperience{
				Company:       company,
				Position:      jsonToString(ep["position"]),
				StartYear:     jsonToYear(ep["start_year"]),
				EndYear:       jsonToYear(ep["end_year"]),
				IsCurrent:     edgeType == "WORKS_AT",
				DurationYears: jsonToFloat(ep["duration_years"]),
			})
		case "GRADUATED_FROM", "STUDIED_AT":
			inst := jsonToString(np["institution"])
			if inst == "" {
				inst = jsonToString(np["name"])
			}
			if inst == "" {
				continue
			}
			edu := CandidateCVEducation{
				Institution:    inst,
				Degree:         firstNonEmpty(jsonToString(ep["degree"]), jsonToString(np["degree"])),
				Field:          firstNonEmpty(jsonToString(ep["field"]), jsonToString(np["field"])),
				GraduationYear: jsonToYear(np["graduation_year"]),
			}
			if edu.GraduationYear == nil {
				edu.GraduationYear = jsonToYear(ep["graduation_year"])
			}
			cv.Education = append(cv.Education, edu)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate candidate cv edges: %w", err)
	}

	// Skills: most years first, then alphabetical.
	sort.SliceStable(cv.Skills, func(i, j int) bool {
		yi, yj := derefFloat(cv.Skills[i].Years), derefFloat(cv.Skills[j].Years)
		if yi != yj {
			return yi > yj
		}
		return strings.ToLower(cv.Skills[i].Name) < strings.ToLower(cv.Skills[j].Name)
	})
	// Experience: current first, then newest start year first.
	sort.SliceStable(cv.Experience, func(i, j int) bool {
		a, b := cv.Experience[i], cv.Experience[j]
		if a.IsCurrent != b.IsCurrent {
			return a.IsCurrent
		}
		return derefInt(a.StartYear) > derefInt(b.StartYear)
	})
	// Education: newest graduation first.
	sort.SliceStable(cv.Education, func(i, j int) bool {
		return derefInt(cv.Education[i].GraduationYear) > derefInt(cv.Education[j].GraduationYear)
	})
	return nil
}

// ─── JSONB value helpers (LLM output is loosely typed: ints, floats, strings, null) ──

func jsonToString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.Trim(string(raw), `"`)
}

func jsonToFloat(raw json.RawMessage) *float64 {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return &f
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return &f
		}
	}
	return nil
}

// jsonToYear accepts 2021, 2021.0, "2021", "2021-03", "Mar 2021" and returns the 4-digit year.
func jsonToYear(raw json.RawMessage) *int {
	if f := jsonToFloat(raw); f != nil {
		y := int(*f)
		if y >= 1900 && y <= 2100 {
			return &y
		}
		return nil
	}
	s := jsonToString(raw)
	if m := yearRegex.FindString(s); m != "" {
		if y, err := strconv.Atoi(m); err == nil {
			return &y
		}
	}
	return nil
}

var yearRegex = regexp.MustCompile(`(19|20)\d{2}`)

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
