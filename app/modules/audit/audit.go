package audit

import (
	"bufio"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// SchemaVersion identifies the audit JSON report schema.
	SchemaVersion = "1.0"
	// DefaultReportDir is the standard directory for generated JSON audit reports.
	DefaultReportDir = ".krewire/audit"
)

var (
	skipDirs = map[string]bool{
		".git":         true,
		".krewire":     true,
		"node_modules": true,
		"vendor":       true,
		"data":         true,
		"dist":         true,
		"target":       true,
		"__pycache__":  true,
		".agents":      true,
	}

	secretRe    = regexp.MustCompile(`(-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----|AKIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{30,}|sk-[A-Za-z0-9_-]{24,})`)
	sqlFmtRe    = regexp.MustCompile(`(?i)fmt\.Sprintf\(\s*["'\x60][^"'\x60]*\b(SELECT\s+.+\s+FROM|INSERT\s+INTO|UPDATE\s+\w+\s+SET|DELETE\s+FROM)\b[^"'\x60]*%[svqd]`)
	shellExecRe = regexp.MustCompile(`exec\.Command(Context)?\([^)]*"(sh|bash)"\s*,\s*"-c"`)
	tlsSkipRe   = regexp.MustCompile(`InsecureSkipVerify\s*:\s*true`)
	permRe      = regexp.MustCompile(`\b0o?(777|666)\b`)
	tmplBypass  = regexp.MustCompile(`\btemplate\.(HTML|JS|CSS|HTMLAttr|URL)\(`)
	markerRe    = regexp.MustCompile(`//\s*(TODO|FIXME|HACK)\b`)
	todoPanicRe = regexp.MustCompile(`(?i)panic\(\s*"(not implemented|todo|unimplemented)`)
)

// Run scans root and returns a structured health, dead-code, and security Report.
func Run(root string, opts Options) (*Report, error) {
	start := time.Now()
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if opts.MaxFuncLen <= 0 {
		opts.MaxFuncLen = 150
	}

	disabled := make(map[string]bool, len(opts.Disable))
	for _, id := range opts.Disable {
		disabled[strings.ToUpper(strings.TrimSpace(id))] = true
	}
	allowedCats := make(map[Category]bool, len(opts.Categories))
	for _, c := range opts.Categories {
		allowedCats[c] = true
	}
	rules := ruleIndex()

	enabled := func(id string) bool {
		if disabled[id] {
			return false
		}
		if len(allowedCats) > 0 {
			r, ok := rules[id]
			return ok && allowedCats[r.Category]
		}
		return true
	}

	var findings []Finding
	emit := func(id, file string, line int, symbol, msg string) {
		if !enabled(id) {
			return
		}
		r := rules[id]
		findings = append(findings, Finding{
			RuleID:   id,
			Category: r.Category,
			Severity: r.Severity,
			File:     filepath.ToSlash(file),
			Line:     line,
			Symbol:   symbol,
			Message:  msg,
			FixHint:  r.FixHint,
		})
	}

	pkgFiles := make(map[string][]string)
	filesScanned := 0

	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != absRoot && skipDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		// SEC-008: sensitive files inside repository
		if isSensitiveFile(name) {
			emit("SEC-008", relSlash, 0, "", "sensitive file found in repository: "+name)
		}

		if strings.HasSuffix(name, ".go") {
			filesScanned++
			dir := filepath.Dir(path)
			pkgFiles[dir] = append(pkgFiles[dir], path)
			scanGoText(path, relSlash, emit)
		} else if strings.HasSuffix(name, ".kiw") {
			filesScanned++
			scanKiwSecurity(path, relSlash, emit)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Package-level AST analysis (dead code, unreachable code, weak hashes, func size, missing tests, SRP)
	pkgsScanned := 0
	var decomp []DecompositionHint
	for dir, files := range pkgFiles {
		pkgsScanned++
		decomp = append(decomp, analyzeGoPackage(absRoot, dir, files, opts, emit)...)
	}
	sort.Slice(decomp, func(i, j int) bool {
		if decomp[i].Score != decomp[j].Score {
			return decomp[i].Score > decomp[j].Score
		}
		return decomp[i].File < decomp[j].File
	})

	sort.Slice(findings, func(i, j int) bool {
		ri, rj := findings[i].Severity.Rank(), findings[j].Severity.Rank()
		if ri != rj {
			return ri > rj
		}
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].RuleID < findings[j].RuleID
	})

	bySev := map[Severity]int{
		SeverityCritical: 0,
		SeverityHigh:     0,
		SeverityMedium:   0,
		SeverityLow:      0,
		SeverityInfo:     0,
	}
	byCat := map[Category]int{
		CategorySecurity: 0,
		CategoryDeadCode: 0,
		CategoryHealth:   0,
		CategorySRP:      0,
	}
	passed := true
	for _, f := range findings {
		bySev[f.Severity]++
		byCat[f.Category]++
		if opts.FailOn != "" && f.Severity.Rank() >= opts.FailOn.Rank() {
			passed = false
		}
	}

	if findings == nil {
		findings = []Finding{}
	}

	return &Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Root:          absRoot,
		DurationMS:    time.Since(start).Milliseconds(),
		Summary: Summary{
			Total:           len(findings),
			BySeverity:      bySev,
			ByCategory:      byCat,
			FilesScanned:    filesScanned,
			PackagesScanned: pkgsScanned,
			FailOn:          opts.FailOn,
			Passed:          passed,
		},
		Findings:      findings,
		Decomposition: decomp,
	}, nil
}

// WriteReport saves the JSON report to .krewire/audit/audit-<timestamp>.json and
// updates .krewire/audit/latest.json. If outPath is non-empty, writes only there.
func WriteReport(root string, rep *Report, outPath string) (string, string, error) {
	if outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
			return "", "", err
		}
		rep.ReportPath = outPath
		data, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return "", "", err
		}
		if err := os.WriteFile(outPath, append(data, '\n'), 0o640); err != nil {
			return "", "", err
		}
		return outPath, "", nil
	}

	dir := filepath.Join(root, filepath.FromSlash(DefaultReportDir))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	ts := time.Now().UTC().Format("20060102T150405Z")
	stamped := filepath.Join(dir, "audit-"+ts+".json")
	latest := filepath.Join(dir, "latest.json")
	rep.ReportPath = stamped
	rep.LatestPath = latest

	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return "", "", err
	}
	data = append(data, '\n')
	if err := os.WriteFile(stamped, data, 0o640); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(latest, data, 0o640); err != nil {
		return "", "", err
	}
	return stamped, latest, nil
}

func isSensitiveFile(name string) bool {
	lower := strings.ToLower(name)
	if lower == ".env" || (strings.HasPrefix(lower, ".env.") &&
		lower != ".env.example" && lower != ".env.sample" && lower != ".env.template") {
		return true
	}
	if strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".p12") {
		return true
	}
	return false
}

func scanGoText(path, rel string, emit func(id, file string, line int, symbol, msg string)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	isTest := strings.HasSuffix(rel, "_test.go")
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := sc.Text()
		if !isTest && secretRe.MatchString(line) {
			emit("SEC-001", rel, lineNo, "", "possible hardcoded secret or private key material")
		}
		if !isTest && sqlFmtRe.MatchString(line) {
			emit("SEC-002", rel, lineNo, "", "SQL query constructed via fmt.Sprintf")
		}
		if !isTest && shellExecRe.MatchString(line) {
			emit("SEC-003", rel, lineNo, "", "shell invocation via exec.Command with -c")
		}
		if !isTest && tlsSkipRe.MatchString(line) {
			emit("SEC-004", rel, lineNo, "", "InsecureSkipVerify set to true")
		}
		if !isTest && permRe.MatchString(line) {
			emit("SEC-006", rel, lineNo, "", "overly permissive file mode (0666/0777)")
		}
		if !isTest && tmplBypass.MatchString(line) {
			emit("SEC-007", rel, lineNo, "", "template safe-type conversion bypasses auto-escaping")
		}
		if markerRe.MatchString(line) {
			emit("HLT-003", rel, lineNo, "", strings.TrimSpace(line))
		}
		if !isTest && todoPanicRe.MatchString(line) {
			emit("HLT-004", rel, lineNo, "", "not-implemented panic placeholder")
		}
	}
}

type declInfo struct {
	name string
	file string
	line int
}

func analyzeGoPackage(absRoot, dir string, files []string, opts Options, emit func(id, file string, line int, symbol, msg string)) []DecompositionHint {
	maxFuncLen := opts.MaxFuncLen
	fset := token.NewFileSet()
	var parsed []*ast.File
	var rels []string
	hasProd := false
	hasTest := false
	prodCount := 0

	for _, path := range files {
		isTest := strings.HasSuffix(path, "_test.go")
		if isTest {
			hasTest = true
		} else {
			hasProd = true
			prodCount++
		}
		af, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			continue
		}
		rel, _ := filepath.Rel(absRoot, path)
		parsed = append(parsed, af)
		rels = append(rels, filepath.ToSlash(rel))
	}

	if hasProd && !hasTest && prodCount > 0 {
		relDir, _ := filepath.Rel(absRoot, dir)
		relDirSlash := filepath.ToSlash(relDir)
		if !strings.HasPrefix(relDirSlash, "cmd/") && relDirSlash != "cmd" && !strings.Contains(relDirSlash, "/testdata") {
			emit("HLT-002", relDirSlash, 0, "", "package has Go source files without *_test.go")
		}
	}

	declFuncs := make(map[string]declInfo)
	declTypes := make(map[string]declInfo)
	declVars := make(map[string]declInfo)
	usedIdents := make(map[string]int)

	for i, af := range parsed {
		rel := rels[i]
		isTest := strings.HasSuffix(rel, "_test.go")

		// Check weak crypto imports
		if !isTest {
			for _, imp := range af.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if p == "crypto/md5" || p == "crypto/sha1" {
					line := fset.Position(imp.Pos()).Line
					emit("SEC-005", rel, line, p, "weak cryptographic hash package imported: "+p)
				}
			}
		}

		// Collect top-level unexported declarations
		for _, decl := range af.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !isTest {
					startLine := fset.Position(d.Pos()).Line
					endLine := fset.Position(d.End()).Line
					if endLine-startLine+1 > maxFuncLen {
						emit("HLT-001", rel, startLine, d.Name.Name, "function exceeds "+strconv.Itoa(maxFuncLen)+" lines ("+strconv.Itoa(endLine-startLine+1)+" lines)")
					}
					if d.Body != nil {
						checkUnreachable(fset, rel, d.Body.List, emit)
					}
				}
				if d.Recv == nil && !isTest {
					name := d.Name.Name
					if !ast.IsExported(name) && name != "init" && name != "main" && name != "_" {
						declFuncs[name] = declInfo{name: name, file: rel, line: fset.Position(d.Pos()).Line}
					}
				}
			case *ast.GenDecl:
				if isTest {
					continue
				}
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						name := s.Name.Name
						if !ast.IsExported(name) && name != "_" {
							declTypes[name] = declInfo{name: name, file: rel, line: fset.Position(s.Pos()).Line}
						}
					case *ast.ValueSpec:
						for _, id := range s.Names {
							name := id.Name
							if !ast.IsExported(name) && name != "_" {
								declVars[name] = declInfo{name: name, file: rel, line: fset.Position(id.Pos()).Line}
							}
						}
					}
				}
			}
		}

		// Count every identifier reference across the whole package (including tests)
		ast.Inspect(af, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			// Ignore the identifier itself in its own selector field? Counted broadly to minimize false positives.
			usedIdents[id.Name]++
			return true
		})
	}

	// Any unexported declaration seen only once (its own declaration site) is unused.
	for name, info := range declFuncs {
		if usedIdents[name] <= 1 {
			emit("DEAD-001", info.file, info.line, name, "unexported function "+name+" appears unused")
		}
	}
	for name, info := range declTypes {
		if usedIdents[name] <= 1 {
			emit("DEAD-002", info.file, info.line, name, "unexported type "+name+" appears unused")
		}
	}
	for name, info := range declVars {
		if usedIdents[name] <= 1 {
			emit("DEAD-003", info.file, info.line, name, "unexported symbol "+name+" appears unused")
		}
	}

	return analyzePackageSRP(fset, parsed, rels, opts, emit)
}

func checkUnreachable(fset *token.FileSet, rel string, stmts []ast.Stmt, emit func(id, file string, line int, symbol, msg string)) {
	terminated := false
	for _, st := range stmts {
		if terminated {
			emit("DEAD-004", rel, fset.Position(st.Pos()).Line, "", "unreachable statement after terminating statement")
			break
		}
		if isTerminating(st) {
			terminated = true
			continue
		}
		// Recurse into nested blocks
		switch s := st.(type) {
		case *ast.IfStmt:
			if s.Body != nil {
				checkUnreachable(fset, rel, s.Body.List, emit)
			}
			if eb, ok := s.Else.(*ast.BlockStmt); ok {
				checkUnreachable(fset, rel, eb.List, emit)
			}
		case *ast.ForStmt:
			if s.Body != nil {
				checkUnreachable(fset, rel, s.Body.List, emit)
			}
		case *ast.RangeStmt:
			if s.Body != nil {
				checkUnreachable(fset, rel, s.Body.List, emit)
			}
		case *ast.BlockStmt:
			checkUnreachable(fset, rel, s.List, emit)
		}
	}
}

func isTerminating(st ast.Stmt) bool {
	switch s := st.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "os" && sel.Sel.Name == "Exit" {
				return true
			}
		}
	}
	return false
}
