// Package cvpdf renders a storage.CandidateCV as an A4 PDF.
//
// Layout: header (name, title, contact), a main column (experience, education)
// and a right sidebar (key figures, skills, languages). Fonts are the Go fonts
// (WGL4 coverage, so Turkish ğ ş ı İ render) embedded from golang.org/x/image.
package cvpdf

import (
	"fmt"
	"io"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"

	"cv-search/internal/storage"
)

const (
	pageW     = 210.0
	pageH     = 297.0
	marginL   = 16.0
	marginR   = 16.0
	marginT   = 18.0
	marginB   = 16.0
	sidebarW  = 56.0
	columnGap = 8.0
	mainW     = pageW - marginL - marginR - sidebarW - columnGap
	sidebarX  = marginL + mainW + columnGap
)

var (
	ink      = rgb{27, 31, 42}
	muted    = rgb{107, 114, 128}
	accent   = rgb{15, 110, 122}
	rule     = rgb{217, 222, 229}
	dotRule  = rgb{200, 205, 212}
	proficTr = map[string]string{"advanced": "ileri", "expert": "uzman", "intermediate": "orta", "beginner": "başlangıç", "basic": "temel"}
)

type rgb struct{ r, g, b int }

// Render writes the PDF for cv to w.
func Render(cv *storage.CandidateCV, w io.Writer) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(marginL, marginT, marginR)
	pdf.SetAutoPageBreak(true, marginB)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetTitle(cv.Name+" – CV", true)
	pdf.SetAuthor("cv-search", true)

	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		setColor(pdf, muted)
		pdf.SetFont("Go", "", 7.5)
		left := fmt.Sprintf("Oluşturuldu %s · Aday #%d", cv.GeneratedAt.Format("02.01.2006"), cv.CandidateID)
		pdf.CellFormat(mainW+columnGap+sidebarW, 5, left, "", 0, "L", false, 0, "")
		pdf.SetX(-marginR - 20)
		pdf.CellFormat(20, 5, fmt.Sprintf("cv-search · %d", pdf.PageNo()), "", 0, "R", false, 0, "")
	})

	pdf.AddPage()
	y := renderHeader(pdf, cv)

	// Sidebar is drawn first, confined to page 1 (no page break); skills that do
	// not fit there flow into the main column, which may page-break freely.
	pdf.SetAutoPageBreak(false, marginB)
	sidebarBottom, overflowSkills := renderSidebar(pdf, cv, y)
	pdf.SetAutoPageBreak(true, marginB)

	pdf.SetXY(marginL, y)
	renderMain(pdf, cv, overflowSkills)

	// Keep the footer clear if the sidebar ran longer than the main column.
	if pdf.PageNo() == 1 && pdf.GetY() < sidebarBottom {
		pdf.SetY(sidebarBottom)
	}

	return pdf.Output(w)
}

func renderHeader(pdf *fpdf.Fpdf, cv *storage.CandidateCV) float64 {
	contentW := pageW - marginL - marginR
	contactW := 62.0
	nameW := contentW - contactW

	pdf.SetXY(marginL, marginT)
	setColor(pdf, ink)
	pdf.SetFont("Go", "B", 22)
	pdf.MultiCell(nameW, 9, cv.Name, "", "L", false)
	if title := strings.Join(compact(cv.Summary.CurrentPosition, cv.Summary.Seniority), " · "); title != "" {
		setColor(pdf, accent)
		pdf.SetFont("Go", "", 12)
		pdf.SetX(marginL)
		pdf.MultiCell(nameW, 6, title, "", "L", false)
	}
	leftBottom := pdf.GetY()

	// Contact block, right aligned, top of header.
	lines := compact(cv.Email, cv.Phone, cv.Location)
	pdf.SetXY(marginL+nameW, marginT+1)
	setColor(pdf, muted)
	pdf.SetFont("Go", "", 9.5)
	for _, l := range lines {
		pdf.SetX(marginL + nameW)
		pdf.CellFormat(contactW, 5, l, "", 2, "R", false, 0, "")
	}
	rightBottom := pdf.GetY()

	y := maxF(leftBottom, rightBottom) + 4
	setDraw(pdf, ink)
	pdf.SetLineWidth(0.5)
	pdf.Line(marginL, y, pageW-marginR, y)
	return y + 8
}

func renderMain(pdf *fpdf.Fpdf, cv *storage.CandidateCV, extraSkills []storage.CandidateCVSkill) {
	// Experience
	sectionTitle(pdf, "DENEYİM", marginL, mainW)
	if len(cv.Experience) == 0 {
		emptyLine(pdf, marginL, mainW)
	}
	for _, e := range cv.Experience {
		startY := pdf.GetY()
		whenW := 26.0

		setColor(pdf, muted)
		pdf.SetFont("Go", "", 9)
		pdf.SetXY(marginL, startY+0.6)
		pdf.CellFormat(whenW, 5, yearSpan(e.StartYear, e.EndYear, e.IsCurrent), "", 0, "L", false, 0, "")

		setColor(pdf, ink)
		pdf.SetFont("Go", "B", 10.5)
		pdf.SetXY(marginL+whenW, startY)
		pdf.MultiCell(mainW-whenW, 5.2, firstNonEmpty(e.Position, "—"), "", "L", false)

		setColor(pdf, muted)
		pdf.SetFont("Go", "", 9.5)
		pdf.SetX(marginL + whenW)
		org := e.Company
		if e.DurationYears != nil && *e.DurationYears > 0 {
			org += " · " + years(*e.DurationYears)
		}
		pdf.MultiCell(mainW-whenW, 5, org, "", "L", false)
		pdf.Ln(2.5)
	}
	pdf.Ln(4)

	// Education
	sectionTitle(pdf, "EĞİTİM", marginL, mainW)
	if len(cv.Education) == 0 {
		emptyLine(pdf, marginL, mainW)
	}
	for _, ed := range cv.Education {
		setColor(pdf, ink)
		pdf.SetFont("Go", "B", 10.5)
		pdf.SetX(marginL)
		title := strings.Join(compact(ed.Degree, ed.Field), ", ")
		if title == "" {
			title = ed.Institution
		}
		pdf.MultiCell(mainW, 5.2, title, "", "L", false)

		setColor(pdf, muted)
		pdf.SetFont("Go", "", 9.5)
		pdf.SetX(marginL)
		sub := ed.Institution
		if ed.GraduationYear != nil {
			sub += fmt.Sprintf(" · %d", *ed.GraduationYear)
		}
		pdf.MultiCell(mainW, 5, sub, "", "L", false)
		pdf.Ln(2)
	}

	// Skills that did not fit in the sidebar
	if len(extraSkills) > 0 {
		pdf.Ln(4)
		sectionTitle(pdf, "DİĞER YETKİNLİKLER", marginL, mainW)
		parts := make([]string, 0, len(extraSkills))
		for _, s := range extraSkills {
			if meta := skillMeta(s); meta != "" {
				parts = append(parts, fmt.Sprintf("%s (%s)", s.Name, meta))
			} else {
				parts = append(parts, s.Name)
			}
		}
		setColor(pdf, ink)
		pdf.SetFont("Go", "", 9.5)
		pdf.SetX(marginL)
		pdf.MultiCell(mainW, 5, strings.Join(parts, " · "), "", "L", false)
	}
}

// renderSidebar draws the sidebar on the current page and returns its bottom y
// plus the skills that did not fit.
func renderSidebar(pdf *fpdf.Fpdf, cv *storage.CandidateCV, top float64) (float64, []storage.CandidateCVSkill) {
	x := sidebarX + 6 // inner padding right of the vertical rule
	w := sidebarW - 6
	y := top

	// Key figures
	pdf.SetXY(x, y)
	figures := [][2]string{}
	if cv.Summary.TotalExperienceYears != nil {
		figures = append(figures, [2]string{trimFloat(*cv.Summary.TotalExperienceYears), "yıl deneyim"})
	}
	if n := len(cv.Experience); n > 0 {
		figures = append(figures, [2]string{fmt.Sprint(n), "şirket"})
	}
	if len(figures) > 0 {
		colW := w / 2
		for i, f := range figures {
			cx := x + float64(i%2)*colW
			if i%2 == 0 && i > 0 {
				y += 12
			}
			pdf.SetXY(cx, y)
			setColor(pdf, ink)
			pdf.SetFont("Go", "B", 15)
			pdf.CellFormat(colW, 7, f[0], "", 2, "L", false, 0, "")
			setColor(pdf, muted)
			pdf.SetFont("Go", "", 8)
			pdf.SetX(cx)
			pdf.CellFormat(colW, 4, f[1], "", 0, "L", false, 0, "")
		}
		y += 12 + 6
		pdf.SetXY(x, y)
	}

	// Skills: only as many rows as fit above the sections below and the footer.
	const skillRowH = 6.2
	reserved := 14.0 // footer clearance
	if len(cv.Languages) > 0 {
		reserved += 18
	}
	if cv.CVFile != nil {
		reserved += 22
	}
	fit := int((pageH - marginB - reserved - pdf.GetY() - 8) / skillRowH)
	if fit < 0 {
		fit = 0
	}
	shown, overflow := cv.Skills, []storage.CandidateCVSkill(nil)
	if len(shown) > fit {
		shown, overflow = cv.Skills[:fit], cv.Skills[fit:]
	}

	sectionTitle(pdf, "YETKİNLİKLER", x, w)
	if len(cv.Skills) == 0 {
		emptyLine(pdf, x, w)
	}
	setDraw(pdf, dotRule)
	pdf.SetLineWidth(0.2)
	for _, s := range shown {
		ly := pdf.GetY()
		setColor(pdf, ink)
		pdf.SetFont("Go", "", 9.5)
		pdf.SetXY(x, ly)
		meta := skillMeta(s)
		metaW := 0.0
		if meta != "" {
			pdf.SetFont("Go", "", 8.5)
			metaW = pdf.GetStringWidth(meta) + 3
			pdf.SetFont("Go", "", 9.5)
		}
		pdf.CellFormat(w-metaW, 5.5, truncate(pdf, s.Name, w-metaW-1), "", 0, "L", false, 0, "")
		if meta != "" {
			setColor(pdf, muted)
			pdf.SetFont("Go", "", 8.5)
			pdf.CellFormat(metaW, 5.5, meta, "", 0, "R", false, 0, "")
		}
		pdf.Line(x, ly+5.8, x+w, ly+5.8)
		pdf.SetY(ly + skillRowH)
	}
	if len(overflow) > 0 {
		setColor(pdf, muted)
		pdf.SetFont("Go", "", 8.5)
		pdf.SetX(x)
		pdf.CellFormat(w, 5, fmt.Sprintf("+%d yetkinlik daha (sol sütunda)", len(overflow)), "", 2, "L", false, 0, "")
	}
	pdf.Ln(5)

	// Languages (omitted when nothing was extracted)
	if len(cv.Languages) > 0 {
		sectionTitle(pdf, "DİLLER", x, w)
		setColor(pdf, ink)
		pdf.SetFont("Go", "", 9.5)
		pdf.SetX(x)
		pdf.MultiCell(w, 5, strings.Join(cv.Languages, " · "), "", "L", false)
		pdf.Ln(5)
	}

	// Source file
	if cv.CVFile != nil {
		sectionTitle(pdf, "KAYNAK CV", x, w)
		setColor(pdf, muted)
		pdf.SetFont("Go", "", 8.5)
		pdf.SetX(x)
		pdf.MultiCell(w, 4.5, fmt.Sprintf("%s\nYüklendi %s", cv.CVFile.Filename, cv.CVFile.UploadedAt.Format("02.01.2006")), "", "L", false)
	}

	bottom := pdf.GetY()

	// Vertical rule separating the columns, page 1 only.
	setDraw(pdf, rule)
	pdf.SetLineWidth(0.3)
	pdf.Line(sidebarX, top-2, sidebarX, bottom)

	return bottom, overflow
}

// ─── helpers ────────────────────────────────────────────────────────────────

func sectionTitle(pdf *fpdf.Fpdf, title string, x, w float64) {
	setColor(pdf, muted)
	pdf.SetFont("Go", "B", 8)
	pdf.SetX(x)
	pdf.CellFormat(w, 5, spaced(title), "", 2, "L", false, 0, "")
	pdf.Ln(1)
}

func emptyLine(pdf *fpdf.Fpdf, x, w float64) {
	setColor(pdf, muted)
	pdf.SetFont("Go", "", 9.5)
	pdf.SetX(x)
	pdf.CellFormat(w, 5, "—", "", 2, "L", false, 0, "")
}

func skillMeta(s storage.CandidateCVSkill) string {
	parts := []string{}
	if p := strings.ToLower(strings.TrimSpace(s.Proficiency)); p != "" {
		if tr, ok := proficTr[p]; ok {
			p = tr
		}
		parts = append(parts, p)
	}
	if s.Years != nil && *s.Years > 0 {
		parts = append(parts, years(*s.Years))
	}
	return strings.Join(parts, " · ")
}

func yearSpan(start, end *int, current bool) string {
	s := "—"
	if start != nil {
		s = fmt.Sprint(*start)
	}
	e := "—"
	if current {
		e = "devam"
	} else if end != nil {
		e = fmt.Sprint(*end)
	}
	return s + "–" + e
}

func years(f float64) string { return trimFloat(f) + " yıl" }

func trimFloat(f float64) string {
	if f == float64(int(f)) {
		return fmt.Sprintf("%d", int(f))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", f), "0"), ".")
}

// spaced letter-spaces an uppercase label (fpdf has no tracking control).
func spaced(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func truncate(pdf *fpdf.Fpdf, s string, w float64) string {
	if pdf.GetStringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && pdf.GetStringWidth(string(r)+"…") > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func compact(vals ...string) []string {
	out := vals[:0:0]
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func setColor(pdf *fpdf.Fpdf, c rgb) { pdf.SetTextColor(c.r, c.g, c.b) }
func setDraw(pdf *fpdf.Fpdf, c rgb)  { pdf.SetDrawColor(c.r, c.g, c.b) }
