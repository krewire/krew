// Package guard provides configurable static analysis rules for `krew guard`
// and MCP `krew_guard`. It ships built-in Krewire & industry-standard rules that
// can be disabled per project alongside user-defined custom rules in
// `guard/<rule-name>.go` (or `.krewire/guard.yaml`).
package guard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Severity indicates the impact level of a guard rule violation.
type Severity string

const (
	SeverityError Severity = "error"
	SeverityWarn  Severity = "warn"
)

// Rule defines a single built-in or project-custom guard check.
type Rule struct {
	ID          string   `yaml:"id" json:"id"`
	Description string   `yaml:"description" json:"description"`
	Pattern     string   `yaml:"pattern" json:"pattern"`
	Include     []string `yaml:"include,omitempty" json:"include,omitempty"`
	Exclude     []string `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	Severity    Severity `yaml:"severity,omitempty" json:"severity"`
	Message     string   `yaml:"message,omitempty" json:"message,omitempty"`
	BuiltIn     bool     `yaml:"-" json:"built_in"`
	Enabled     bool     `yaml:"-" json:"enabled"`

	re *regexp.Regexp
}

// Config is the project-level guard configuration loaded from `.krewire/guard.yaml`
// or `krew.guard.yaml`.
type Config struct {
	Disable []string `yaml:"disable" json:"disable"`
	Rules   []Rule   `yaml:"rules" json:"rules"`
}

// Finding represents a single rule match in a source file.
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Severity Severity `json:"severity"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Snippet  string   `json:"snippet"`
	Message  string   `json:"message"`
}

// RunOptions configures a guard scan.
type RunOptions struct {
	Disable []string
	Strict  bool
}

// Report summarizes the outcome of a guard scan.
type Report struct {
	Root          string    `json:"root"`
	ConfigPath    string    `json:"config_path,omitempty"`
	RulesCount    int       `json:"rules_count"`
	DisabledCount int       `json:"disabled_count"`
	Findings      []Finding `json:"findings,omitempty"`
	Errors        int       `json:"errors"`
	Warnings      int       `json:"warnings"`
	Passed        bool      `json:"passed"`
}

// BuiltInRules returns Krewire's default industry-standard and Krewire-native rules.
func BuiltInRules() []Rule {
	return []Rule{
		{
			ID:          "SEC-001",
			Description: "Detect hardcoded private keys or API credentials (CWE-798)",
			Pattern:     `(?:sk_live_[0-9a-zA-Z]{16,}|ghp_[0-9a-zA-Z]{20,}|AKIA[0-9A-Z]{16}|-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----)`,
			Include:     []string{"*.go", "*.ts", "*.js", "*.py", "*.php", "*.rs"},
			Exclude:     []string{"*_test.go", "*.test.ts", "*testdata*"},
			Severity:    SeverityError,
			Message:     "Hardcoded credential or private key detected; load secrets via environment variables.",
			BuiltIn:     true,
			Enabled:     true,
		},
		{
			ID:          "NET-001",
			Description: "Require ReadHeaderTimeout on http.Server literals (CWE-400 Slowloris)",
			Pattern:     `&http\.Server\{`,
			Include:     []string{"*.go"},
			Exclude:     []string{"*_test.go", "*testdata*"},
			Severity:    SeverityWarn,
			Message:     "Ensure ReadHeaderTimeout is configured on http.Server to prevent Slowloris.",
			BuiltIn:     true,
			Enabled:     true,
		},
		{
			ID:          "SLOP-001",
			Description: "Flag unresolved TODO/FIXME/NotImplemented stubs in production code",
			Pattern:     `(?:\bTODO:|\bFIXME:|\bXXX:|panic\("not implemented"\)|NotImplementedError)`,
			Include:     []string{"*.go", "*.ts", "*.js", "*.py", "*.php", "*.rs"},
			Exclude:     []string{"*_test.go", "*.test.ts", "*testdata*"},
			Severity:    SeverityWarn,
			Message:     "Unresolved stub or placeholder found; complete or track before shipping.",
			BuiltIn:     true,
			Enabled:     true,
		},
		{
			ID:          "SLOP-002",
			Description: "Flag stray debug print statements outside CLI entrypoints and tests",
			Pattern:     `(?:console\.log\(|fmt\.Println\()`,
			Include:     []string{"*.go", "*.ts", "*.js"},
			Exclude:     []string{"*_test.go", "*.test.ts", "cmd/*", "*/cmd/*", "*testdata*"},
			Severity:    SeverityWarn,
			Message:     "Debug print statement found; prefer structured logging.",
			BuiltIn:     true,
			Enabled:     true,
		},
		{
			ID:          "UI-001",
			Description: "Disallow inline <script> blocks or onclick= handlers in .kiw templates",
			Pattern:     `(?:<script\b|\bonclick=)`,
			Include:     []string{"*.kiw"},
			Severity:    SeverityError,
			Message:     "Avoid inline <script> or onclick= in .kiw; use TypeScript behaviors in ts/ui.",
			BuiltIn:     true,
			Enabled:     true,
		},
	}
}

// FindConfig locates `guard/` directory, `.krewire/guard.yaml`, or `krew.guard.yaml` under root.
func FindConfig(root string) string {
	guardDir := filepath.Join(root, "guard")
	if info, err := os.Stat(guardDir); err == nil && info.IsDir() {
		return guardDir
	}
	for _, rel := range []string{filepath.Join(".krewire", "guard.yaml"), "krew.guard.yaml"} {
		cand := filepath.Join(root, rel)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

// LoadRules resolves built-in and project-custom rules from `guard/*.go` and/or
// `.krewire/guard.yaml`, applying disable lists.
func LoadRules(root string, extraDisable []string) ([]Rule, string, error) {
	disabled := make(map[string]bool)
	for _, id := range extraDisable {
		if t := strings.ToUpper(strings.TrimSpace(id)); t != "" {
			disabled[t] = true
		}
	}

	var customRules []Rule
	cfgPath := ""

	guardDir := filepath.Join(root, "guard")
	if info, err := os.Stat(guardDir); err == nil && info.IsDir() {
		cfgPath = guardDir
		goDisable, goRules, err := loadGoRulesDir(guardDir)
		if err != nil {
			return nil, guardDir, err
		}
		for _, id := range goDisable {
			if t := strings.ToUpper(strings.TrimSpace(id)); t != "" {
				disabled[t] = true
			}
		}
		customRules = append(customRules, goRules...)
	}

	for _, rel := range []string{filepath.Join(".krewire", "guard.yaml"), "krew.guard.yaml"} {
		cand := filepath.Join(root, rel)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			if cfgPath == "" {
				cfgPath = cand
			}
			raw, err := os.ReadFile(cand)
			if err != nil {
				return nil, cand, fmt.Errorf("read guard config %s: %w", cand, err)
			}
			var cfg Config
			if err := yaml.Unmarshal(raw, &cfg); err != nil {
				return nil, cand, fmt.Errorf("parse guard config %s: %w", cand, err)
			}
			for _, id := range cfg.Disable {
				if t := strings.ToUpper(strings.TrimSpace(id)); t != "" {
					disabled[t] = true
				}
			}
			customRules = append(customRules, cfg.Rules...)
			break
		}
	}

	rules := BuiltInRules()
	for i := range rules {
		if disabled[strings.ToUpper(rules[i].ID)] {
			rules[i].Enabled = false
			continue
		}
		re, err := regexp.Compile(rules[i].Pattern)
		if err != nil {
			return nil, cfgPath, fmt.Errorf("compile built-in rule %s: %w", rules[i].ID, err)
		}
		rules[i].re = re
	}

	for _, cr := range customRules {
		cr.ID = strings.TrimSpace(cr.ID)
		if cr.ID == "" {
			return nil, cfgPath, fmt.Errorf("custom guard rule missing id")
		}
		if cr.Pattern == "" {
			return nil, cfgPath, fmt.Errorf("custom guard rule %s missing pattern", cr.ID)
		}
		if cr.Severity == "" {
			cr.Severity = SeverityError
		}
		if cr.Message == "" {
			cr.Message = cr.Description
		}
		cr.BuiltIn = false
		cr.Enabled = !disabled[strings.ToUpper(cr.ID)]
		if cr.Enabled {
			re, err := regexp.Compile(cr.Pattern)
			if err != nil {
				return nil, cfgPath, fmt.Errorf("compile custom rule %s: %w", cr.ID, err)
			}
			cr.re = re
		}
		rules = append(rules, cr)
	}

	return rules, cfgPath, nil
}

// Run scans files under root against all enabled built-in and custom rules.
func Run(root string, opts RunOptions) (*Report, error) {
	rules, cfgPath, err := LoadRules(root, opts.Disable)
	if err != nil {
		return nil, err
	}

	rep := &Report{
		Root:       root,
		ConfigPath: cfgPath,
		RulesCount: len(rules),
	}
	var active []Rule
	for _, r := range rules {
		if r.Enabled {
			active = append(active, r)
		} else {
			rep.DisabledCount++
		}
	}

	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "dist" || name == "vendor" || name == ".krewire" || name == "target" {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		relSlash := filepath.ToSlash(rel)

		var applicable []Rule
		for _, r := range active {
			if matchesRulePath(relSlash, r.Include, r.Exclude) {
				applicable = append(applicable, r)
			}
		}
		if len(applicable) == 0 {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			trimmed := strings.TrimSpace(line)
			for _, r := range applicable {
				if r.ID == "NET-001" && strings.Contains(line, "ReadHeaderTimeout") {
					continue
				}
				if r.re.MatchString(line) {
					if r.ID == "NET-001" && blockHasField(lines, idx, "ReadHeaderTimeout") {
						continue
					}
					f := Finding{
						RuleID:   r.ID,
						Severity: r.Severity,
						File:     relSlash,
						Line:     idx + 1,
						Snippet:  truncateSnippet(trimmed, 120),
						Message:  r.Message,
					}
					rep.Findings = append(rep.Findings, f)
					if r.Severity == SeverityError {
						rep.Errors++
					} else {
						rep.Warnings++
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	rep.Passed = rep.Errors == 0 && (!opts.Strict || rep.Warnings == 0)
	return rep, nil
}

// InitConfig creates a starter `guard/proj_001.go` rule under root.
func InitConfig(root string) (string, error) {
	target := filepath.Join(root, "guard", "proj_001.go")
	if _, err := os.Stat(target); err == nil {
		return target, fmt.Errorf("%s already exists", target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	starter := `package guard

// Disable lists built-in rule IDs to skip (run 'krew guard list' to see all built-in rules).
var Disable = []string{
	// "SLOP-002",
}

// Rule defines a custom project guard rule.
var Rule = struct {
	ID          string
	Description string
	Pattern     string
	Include     []string
	Exclude     []string
	Severity    string
	Message     string
}{
	ID:          "PROJ-001",
	Description: "Example custom project rule",
	Pattern:     ` + "`TODO_BLOCKER`" + `,
	Include:     []string{"*.go", "*.ts"},
	Exclude:     []string{"*_test.go", "*.test.ts", "guard/*"},
	Severity:    "error",
	Message:     "Resolve TODO_BLOCKER before committing.",
}
`
	if err := os.WriteFile(target, []byte(starter), 0o600); err != nil {
		return "", err
	}
	return target, nil
}

func loadGoRulesDir(dir string) ([]string, []Rule, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("read guard dir %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	fset := token.NewFileSet()
	var disable []string
	var rules []Rule

	for _, name := range names {
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, nil, fmt.Errorf("parse guard rule %s: %w", path, err)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, val := range vs.Values {
						if i < len(vs.Names) && vs.Names[i].Name == "Disable" {
							if lit, ok := val.(*ast.CompositeLit); ok {
								disable = append(disable, extractStringSlice(lit)...)
							}
							continue
						}
						rules = append(rules, extractRulesFromExpr(val)...)
					}
				}
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				for _, stmt := range d.Body.List {
					ret, ok := stmt.(*ast.ReturnStmt)
					if !ok {
						continue
					}
					for _, res := range ret.Results {
						rules = append(rules, extractRulesFromExpr(res)...)
					}
				}
			}
		}
	}
	return disable, rules, nil
}

func extractRulesFromExpr(expr ast.Expr) []Rule {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	if r, ok := extractRuleFromComposite(lit); ok {
		return []Rule{r}
	}
	var out []Rule
	for _, elt := range lit.Elts {
		if sub, ok := elt.(*ast.CompositeLit); ok {
			if r, ok := extractRuleFromComposite(sub); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

func extractRuleFromComposite(lit *ast.CompositeLit) (Rule, bool) {
	var r Rule
	hasRuleField := false
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch id.Name {
		case "ID":
			if s, ok := extractStringLit(kv.Value); ok {
				r.ID = s
				hasRuleField = true
			}
		case "Description":
			if s, ok := extractStringLit(kv.Value); ok {
				r.Description = s
			}
		case "Pattern":
			if s, ok := extractStringLit(kv.Value); ok {
				r.Pattern = s
				hasRuleField = true
			}
		case "Severity":
			if s, ok := extractStringLit(kv.Value); ok {
				r.Severity = Severity(s)
			}
		case "Message":
			if s, ok := extractStringLit(kv.Value); ok {
				r.Message = s
			}
		case "Include":
			if sl, ok := kv.Value.(*ast.CompositeLit); ok {
				r.Include = extractStringSlice(sl)
			}
		case "Exclude":
			if sl, ok := kv.Value.(*ast.CompositeLit); ok {
				r.Exclude = extractStringSlice(sl)
			}
		}
	}
	return r, hasRuleField
}

func extractStringSlice(lit *ast.CompositeLit) []string {
	var out []string
	for _, elt := range lit.Elts {
		if s, ok := extractStringLit(elt); ok {
			out = append(out, s)
		}
	}
	return out
}

func extractStringLit(expr ast.Expr) (string, bool) {
	bl, ok := expr.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return s, true
}

func matchesRulePath(relSlash string, include, exclude []string) bool {
	base := filepath.Base(relSlash)
	for _, ex := range exclude {
		if matchGlob(ex, relSlash, base) {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, in := range include {
		if matchGlob(in, relSlash, base) {
			return true
		}
	}
	return false
}

func matchGlob(pattern, relSlash, base string) bool {
	if strings.Contains(pattern, "/") {
		ok, _ := filepath.Match(pattern, relSlash)
		if ok {
			return true
		}
		if strings.HasPrefix(pattern, "*") && strings.HasSuffix(pattern, "*") {
			return strings.Contains(relSlash, strings.Trim(pattern, "*"))
		}
		if strings.HasSuffix(pattern, "/*") {
			prefix := strings.TrimSuffix(pattern, "/*")
			if strings.HasPrefix(prefix, "*/") {
				return strings.Contains(relSlash, strings.TrimPrefix(prefix, "*/")+"/")
			}
			return strings.HasPrefix(relSlash, prefix+"/")
		}
		return false
	}
	if strings.HasPrefix(pattern, "*") && strings.HasSuffix(pattern, "*") && len(pattern) > 2 {
		return strings.Contains(relSlash, strings.Trim(pattern, "*"))
	}
	ok, _ := filepath.Match(pattern, base)
	return ok
}

func blockHasField(lines []string, start int, field string) bool {
	end := start + 12
	if end > len(lines) {
		end = len(lines)
	}
	for i := start; i < end; i++ {
		if strings.Contains(lines[i], field) {
			return true
		}
	}
	return false
}

func truncateSnippet(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
