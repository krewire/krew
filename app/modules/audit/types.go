// Package audit runs static code health, dead-code, and security checks and
// emits structured JSON reports under .krewire/audit/.
package audit

import (
	"fmt"
	"strings"
)

// Severity ranks finding impact from lowest to highest.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// Rank returns a numeric ordering where higher means more severe.
func (s Severity) Rank() int {
	switch s {
	case SeverityCritical:
		return 5
	case SeverityHigh:
		return 4
	case SeverityMedium:
		return 3
	case SeverityLow:
		return 2
	case SeverityInfo:
		return 1
	default:
		return 0
	}
}

// ParseSeverity parses a severity label (case-insensitive).
// "none" disables failure thresholds and returns ("", nil).
func ParseSeverity(raw string) (Severity, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "off":
		return "", nil
	case "critical":
		return SeverityCritical, nil
	case "high":
		return SeverityHigh, nil
	case "medium", "med":
		return SeverityMedium, nil
	case "low":
		return SeverityLow, nil
	case "info":
		return SeverityInfo, nil
	default:
		return "", fmt.Errorf("invalid severity %q (valid: critical, high, medium, low, info, none)", raw)
	}
}

// Category groups audit rules by concern.
type Category string

const (
	CategorySecurity Category = "security"
	CategoryDeadCode Category = "dead-code"
	CategoryHealth   Category = "health"
	CategorySRP      Category = "srp"
)

// DecompositionHint summarizes why a Go file or type violates SRP and proposes
// concrete module splits based on concern imports and symbol prefix clusters.
type DecompositionHint struct {
	File            string   `json:"file"`
	Score           int      `json:"score"`
	Lines           int      `json:"lines"`
	Concerns        []string `json:"concerns,omitempty"`
	SymbolGroups    []string `json:"symbol_groups,omitempty"`
	SuggestedSplits []string `json:"suggested_splits,omitempty"`
}

// Rule describes a built-in audit check.
type Rule struct {
	ID          string   `json:"id"`
	Category    Category `json:"category"`
	Severity    Severity `json:"severity"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	FixHint     string   `json:"fix_hint"`
}

// Finding represents one issue detected by audit.
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Category Category `json:"category"`
	Severity Severity `json:"severity"`
	File     string   `json:"file"`
	Line     int      `json:"line,omitempty"`
	Symbol   string   `json:"symbol,omitempty"`
	Message  string   `json:"message"`
	FixHint  string   `json:"fix_hint,omitempty"`
}

// Summary aggregates counts and gate outcome.
type Summary struct {
	Total           int              `json:"total"`
	BySeverity      map[Severity]int `json:"by_severity"`
	ByCategory      map[Category]int `json:"by_category"`
	FilesScanned    int              `json:"files_scanned"`
	PackagesScanned int              `json:"packages_scanned"`
	FailOn          Severity         `json:"fail_on,omitempty"`
	Passed          bool             `json:"passed"`
}

// Report is the JSON document written to .krewire/audit/*.json.
type Report struct {
	SchemaVersion string              `json:"schema_version"`
	GeneratedAt   string              `json:"generated_at"`
	Root          string              `json:"root"`
	DurationMS    int64               `json:"duration_ms"`
	Summary       Summary             `json:"summary"`
	Findings      []Finding           `json:"findings"`
	Decomposition []DecompositionHint `json:"decomposition,omitempty"`
	ReportPath    string              `json:"report_path,omitempty"`
	LatestPath    string              `json:"latest_path,omitempty"`
}

// Options configures an audit scan.
type Options struct {
	Disable       []string
	Categories    []Category
	FailOn        Severity
	MaxFuncLen    int
	MaxFileLines  int
	MaxComplexity int
	MaxImports    int
}
