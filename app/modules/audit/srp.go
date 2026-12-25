package audit

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	defaultMaxFileLines   = 450
	defaultMaxFuncParams  = 6
	defaultMaxComplexity  = 15
	defaultMaxImports     = 15
	defaultMaxStructSize  = 12
	defaultMaxTypeMethods = 12
)

type fileSRPStats struct {
	file       string
	lines      int
	violations int
	concerns   map[string]bool
	symGroups  map[string]int
	topFuncs   []funcWeight
}

type funcWeight struct {
	name string
	cc   int
}

func (s *fileSRPStats) addGroup(name string) {
	if pfx := symbolPrefix(name); pfx != "" {
		s.symGroups[pfx]++
	}
}

func symbolPrefix(name string) string {
	if name == "" || name == "init" || name == "main" || name == "_" {
		return ""
	}
	r := []rune(name)
	start := 0
	var b strings.Builder
	for i := start; i < len(r); i++ {
		if i > start && unicode.IsUpper(r[i]) && unicode.IsLower(r[i-1]) {
			break
		}
		if r[i] == '_' && i > start {
			break
		}
		b.WriteRune(unicode.ToLower(r[i]))
	}
	pfx := b.String()
	if len(pfx) < 3 {
		return ""
	}
	return pfx
}

func classifyImportConcern(impPath string) string {
	switch {
	case impPath == "net/http" || strings.HasPrefix(impPath, "net/http/") || strings.Contains(impPath, "/web/router") || strings.Contains(impPath, "/web/server"):
		return "http"
	case impPath == "database/sql" || strings.HasPrefix(impPath, "database/") || strings.Contains(impPath, "/data/db/") || strings.HasSuffix(impPath, "/data"):
		return "database"
	case impPath == "html/template" || impPath == "text/template" || strings.Contains(impPath, "/ui/"):
		return "render"
	case impPath == "os/exec":
		return "exec"
	case impPath == "net/smtp" || strings.Contains(impPath, "/mail"):
		return "mail"
	case impPath == "crypto/tls" || impPath == "crypto/rsa" || impPath == "crypto/ed25519" || strings.Contains(impPath, "/security"):
		return "security"
	case impPath == "flag" || strings.Contains(impPath, "/tui/"):
		return "cli"
	default:
		return ""
	}
}

func isGeneratedFile(af *ast.File) bool {
	for _, cg := range af.Comments {
		for _, c := range cg.List {
			if strings.Contains(c.Text, "Code generated") && strings.Contains(c.Text, "DO NOT EDIT") {
				return true
			}
		}
	}
	return false
}

func cyclomaticComplexity(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	cc := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
			cc++
		case *ast.BinaryExpr:
			if node.Op == token.LAND || node.Op == token.LOR {
				cc++
			}
		}
		return true
	})
	return cc
}

func countFieldListParams(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			n++
		} else {
			n += len(f.Names)
		}
	}
	return n
}

func analyzePackageSRP(
	fset *token.FileSet,
	parsed []*ast.File,
	rels []string,
	opts Options,
	emit func(id, file string, line int, symbol, msg string),
) []DecompositionHint {
	maxFile := opts.MaxFileLines
	if maxFile <= 0 {
		maxFile = defaultMaxFileLines
	}
	maxImports := opts.MaxImports
	if maxImports <= 0 {
		maxImports = defaultMaxImports
	}
	maxCC := opts.MaxComplexity
	if maxCC <= 0 {
		maxCC = defaultMaxComplexity
	}

	type structRec struct {
		name    string
		file    string
		line    int
		fields  int
		methods int
		groups  map[string]int
	}
	structs := make(map[string]*structRec)
	fileStats := make(map[string]*fileSRPStats)
	getStats := func(rel string, lines int) *fileSRPStats {
		st, ok := fileStats[rel]
		if !ok {
			st = &fileSRPStats{
				file:      rel,
				lines:     lines,
				concerns:  make(map[string]bool),
				symGroups: make(map[string]int),
			}
			fileStats[rel] = st
		}
		return st
	}

	// Pass 1: file-level metrics and struct declarations.
	for i, af := range parsed {
		rel := rels[i]
		if strings.HasSuffix(rel, "_test.go") || isGeneratedFile(af) {
			continue
		}
		tf := fset.File(af.Pos())
		lineCount := 0
		if tf != nil {
			lineCount = tf.LineCount()
		}
		st := getStats(rel, lineCount)

		if lineCount > maxFile {
			st.violations += 2
			emit("SRP-001", rel, 1, filepath.Base(rel), fmt.Sprintf("file has %d lines (max %d)", lineCount, maxFile))
		}

		impCount := 0
		for _, imp := range af.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || p == "_" {
				continue
			}
			impCount++
			if c := classifyImportConcern(p); c != "" {
				st.concerns[c] = true
			}
		}
		if len(st.concerns) >= 3 {
			sortedConcerns := sortedKeys(st.concerns)
			st.violations += 2
			emit("SRP-003", rel, 1, filepath.Base(rel), fmt.Sprintf("file mixes %d concerns: %s", len(sortedConcerns), strings.Join(sortedConcerns, ", ")))
		}
		if impCount > maxImports {
			st.violations++
			emit("SRP-004", rel, 1, filepath.Base(rel), fmt.Sprintf("file imports %d packages (max %d)", impCount, maxImports))
		}

		for _, decl := range af.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					sd, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					fields := countFieldListParams(sd.Fields)
					structs[ts.Name.Name] = &structRec{
						name:   ts.Name.Name,
						file:   rel,
						line:   fset.Position(ts.Pos()).Line,
						fields: fields,
						groups: make(map[string]int),
					}
				}
			case *ast.FuncDecl:
				st.addGroup(d.Name.Name)
				startLine := fset.Position(d.Pos()).Line
				params := countFieldListParams(d.Type.Params)
				if params > defaultMaxFuncParams {
					st.violations++
					emit("SRP-005", rel, startLine, d.Name.Name, fmt.Sprintf("function %s has %d parameters (max %d)", d.Name.Name, params, defaultMaxFuncParams))
				}
				cc := cyclomaticComplexity(d.Body)
				st.topFuncs = append(st.topFuncs, funcWeight{name: d.Name.Name, cc: cc})
				if cc > maxCC {
					st.violations++
					emit("SRP-005", rel, startLine, d.Name.Name, fmt.Sprintf("function %s has cyclomatic complexity %d (max %d)", d.Name.Name, cc, maxCC))
				}
			}
		}
	}

	// Pass 2: count methods per struct across the whole package.
	for i, af := range parsed {
		rel := rels[i]
		if strings.HasSuffix(rel, "_test.go") || isGeneratedFile(af) {
			continue
		}
		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
				continue
			}
			recvName := receiverTypeName(fn.Recv.List[0].Type)
			if sr, ok := structs[recvName]; ok {
				sr.methods++
				if pfx := symbolPrefix(fn.Name.Name); pfx != "" {
					sr.groups[pfx]++
				}
			}
		}
	}

	for _, sr := range structs {
		if sr.fields > defaultMaxStructSize || sr.methods > defaultMaxTypeMethods {
			if st, ok := fileStats[sr.file]; ok {
				st.violations += 2
			}
			hint := ""
			if top := topGroups(sr.groups, 3); len(top) > 0 {
				hint = "; groups: " + strings.Join(top, ", ")
			}
			emit("SRP-002", sr.file, sr.line, sr.name, fmt.Sprintf("struct %s has %d fields and %d methods (max %d/%d)%s", sr.name, sr.fields, sr.methods, defaultMaxStructSize, defaultMaxTypeMethods, hint))
		}
	}

	var hints []DecompositionHint
	for _, st := range fileStats {
		if st.violations < 2 {
			continue
		}
		concerns := sortedKeys(st.concerns)
		groups := topGroups(st.symGroups, 4)
		hints = append(hints, DecompositionHint{
			File:            st.file,
			Score:           st.violations,
			Lines:           st.lines,
			Concerns:        concerns,
			SymbolGroups:    groups,
			SuggestedSplits: suggestSplits(st.file, concerns, st.symGroups, st.topFuncs),
		})
	}
	sort.Slice(hints, func(i, j int) bool {
		if hints[i].Score != hints[j].Score {
			return hints[i].Score > hints[j].Score
		}
		return hints[i].File < hints[j].File
	})
	return hints
}

func receiverTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return receiverTypeName(e.X)
	case *ast.IndexExpr:
		return receiverTypeName(e.X)
	case *ast.IndexListExpr:
		return receiverTypeName(e.X)
	default:
		return ""
	}
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func topGroups(m map[string]int, limit int) []string {
	type kv struct {
		k string
		v int
	}
	var pairs []kv
	for k, v := range m {
		if v >= 2 {
			pairs = append(pairs, kv{k, v})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].v != pairs[j].v {
			return pairs[i].v > pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	if len(pairs) > limit {
		pairs = pairs[:limit]
	}
	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, fmt.Sprintf("%s* (%d)", p.k, p.v))
	}
	return out
}

func suggestSplits(rel string, concerns []string, symGroups map[string]int, topFuncs []funcWeight) []string {
	base := strings.TrimSuffix(filepath.Base(rel), ".go")
	dir := filepath.ToSlash(filepath.Dir(rel))
	seen := make(map[string]bool)
	var out []string
	add := func(suffix string) {
		name := base + "_" + suffix + ".go"
		if dir != "." && dir != "" {
			name = dir + "/" + name
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, c := range concerns {
		add(c)
	}
	if len(out) < 2 {
		type kv struct {
			k string
			v int
		}
		var pairs []kv
		for k, v := range symGroups {
			if v >= 2 {
				pairs = append(pairs, kv{k, v})
			}
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].v != pairs[j].v {
				return pairs[i].v > pairs[j].v
			}
			return pairs[i].k < pairs[j].k
		})
		for _, p := range pairs {
			if len(out) >= 3 {
				break
			}
			add(p.k)
		}
	}
	if len(out) == 0 && len(topFuncs) > 0 {
		sorted := append([]funcWeight(nil), topFuncs...)
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].cc != sorted[j].cc {
				return sorted[i].cc > sorted[j].cc
			}
			return sorted[i].name < sorted[j].name
		})
		for _, fn := range sorted {
			if len(out) >= 3 {
				break
			}
			if pfx := symbolPrefix(fn.name); pfx != "" && pfx != "run" && pfx != base {
				add(pfx)
			}
		}
	}
	return out
}
