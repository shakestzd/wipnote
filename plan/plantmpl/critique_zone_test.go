package plantmpl_test

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/plan/plantmpl"
)

// ---------------------------------------------------------------------------
// CritiqueZone.Render — assumption verification section
// ---------------------------------------------------------------------------

func TestCritiqueZoneRenderAssumptionBadges(t *testing.T) {
	cz := &plantmpl.CritiqueZone{
		Assumptions: []plantmpl.AssumptionResult{
			{Text: "Cache is warm", Badge: "verified", Evidence: "load test shows p99"},
			{Text: "Redis available", Badge: "falsified", Evidence: "staging uses in-memory"},
			{Text: "Auth optional", Badge: "unknown"},
		},
	}

	var buf bytes.Buffer
	if err := cz.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()

	// Text content
	if !strings.Contains(html, "Cache is warm") {
		t.Error("missing assumption text: Cache is warm")
	}
	if !strings.Contains(html, "Redis available") {
		t.Error("missing assumption text: Redis available")
	}
	if !strings.Contains(html, "Auth optional") {
		t.Error("missing assumption text: Auth optional")
	}

	// Badge classes
	if !strings.Contains(html, "badge-approved") {
		t.Error("verified assumption should use badge-approved class")
	}
	if !strings.Contains(html, "badge-blocked") {
		t.Error("falsified assumption should use badge-blocked class")
	}
	if !strings.Contains(html, "badge-pending") {
		t.Error("unknown assumption should use badge-pending class")
	}

	// Evidence
	if !strings.Contains(html, "load test shows p99") {
		t.Error("missing evidence text")
	}
}

// ---------------------------------------------------------------------------
// CritiqueZone.Render — dual critic columns
// ---------------------------------------------------------------------------

func TestCritiqueZoneRenderOnlyGeminiCritique(t *testing.T) {
	cz := &plantmpl.CritiqueZone{
		GeminiCritique: template.HTML("<p>Only Gemini ran.</p>"),
	}

	var buf bytes.Buffer
	if err := cz.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, "Design Critique") {
		t.Error("missing Design Critique heading when only first critic present")
	}
	if strings.Contains(html, "Feasibility Critique") {
		t.Error("Feasibility Critique should not appear when empty")
	}
}

// ---------------------------------------------------------------------------
// CritiqueZone.Render — risk table
// ---------------------------------------------------------------------------

func TestCritiqueZoneRenderRiskTable(t *testing.T) {
	cz := &plantmpl.CritiqueZone{
		RiskTable: []plantmpl.RiskRow{
			{Risk: "DB migration fails", Severity: "High", Mitigation: "Rollback script"},
			{Risk: "Cache stampede", Severity: "Medium", Mitigation: "Jitter plus backoff"},
			{Risk: "Minor perf dip", Severity: "Low", Mitigation: "Monitor metrics"},
		},
	}

	var buf bytes.Buffer
	if err := cz.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()

	// Table headers
	if !strings.Contains(html, "<th>Risk</th>") {
		t.Error("missing Risk column header")
	}
	if !strings.Contains(html, "<th>Severity</th>") {
		t.Error("missing Severity column header")
	}
	if !strings.Contains(html, "<th>Mitigation</th>") {
		t.Error("missing Mitigation column header")
	}

	// Row content
	if !strings.Contains(html, "DB migration fails") {
		t.Error("missing risk row: DB migration fails")
	}
	if !strings.Contains(html, "Rollback script") {
		t.Error("missing mitigation: Rollback script")
	}

	// Severity badges
	if !strings.Contains(html, "badge-blocked") {
		t.Error("High severity should use badge-blocked class")
	}
	if !strings.Contains(html, "badge-revision") {
		t.Error("Medium severity should use badge-revision class")
	}
}

// ---------------------------------------------------------------------------
// CritiqueZone.Render — HTML content not escaped
// ---------------------------------------------------------------------------

func TestCritiqueZoneRenderHTMLNotEscaped(t *testing.T) {
	cz := &plantmpl.CritiqueZone{
		GeminiCritique:  template.HTML("<strong>Bold Gemini</strong>"),
		CopilotCritique: template.HTML("<em>Italic Copilot</em>"),
		Synthesis:       template.HTML("<ul><li>Point one</li></ul>"),
	}

	var buf bytes.Buffer
	if err := cz.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()

	// template.HTML values must not be escaped
	if !strings.Contains(html, "<strong>Bold Gemini</strong>") {
		t.Error("GeminiCritique HTML was escaped — expected raw <strong> tags")
	}
	if !strings.Contains(html, "<em>Italic Copilot</em>") {
		t.Error("CopilotCritique HTML was escaped — expected raw <em> tags")
	}
	if !strings.Contains(html, "<ul><li>Point one</li></ul>") {
		t.Error("Synthesis HTML was escaped — expected raw <ul> tags")
	}
}
