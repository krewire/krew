package commands

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pkg.krewire.com/go/ui/kiw"
)

// lintGoRoots validates Go source formatting (gofmt) and authoring conventions
// without running external subprocesses. Security and architectural health
// checks live in `krew audit`.
func lintGoRoots(roots []string) (filesChecked int, errs []kiw.Diagnostic, warns []kiw.Diagnostic, err error) {
	var files []string
	seen := make(map[string]bool)

	for _, root := range roots {
		info, statErr := os.Stat(root)
		if statErr != nil {
			return 0, nil, nil, statErr
		}
		if !info.IsDir() {
			if strings.HasSuffix(root, ".go") && !seen[root] {
				seen[root] = true
				files = append(files, root)
			}
			continue
		}
		walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", ".krewire", "vendor", "testdata", "data":
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(d.Name(), ".go") && !seen[p] {
				seen[p] = true
				files = append(files, p)
			}
			return nil
		})
		if walkErr != nil {
			return 0, nil, nil, walkErr
		}
	}

	sort.Strings(files)
	fset := token.NewFileSet()
	for _, p := range files {
		src, readErr := os.ReadFile(p)
		if readErr != nil {
			return filesChecked, errs, warns, readErr
		}
		filesChecked++

		// GO-FMT-001: check gofmt compliance without spawning subprocesses.
		formatted, fmtErr := format.Source(src)
		if fmtErr != nil {
			errs = append(errs, kiw.Diagnostic{
				File:    p,
				Line:    1,
				Col:     1,
				Message: fmt.Sprintf("[GO-SYN-001] syntax error: %v", fmtErr),
			})
			continue
		}
		if !bytes.Equal(src, formatted) {
			warns = append(warns, kiw.Diagnostic{
				File:    p,
				Line:    1,
				Col:     1,
				Message: "[GO-FMT-001] file is not gofmt-formatted",
				Hint:    "run `krew fmt --write` or `gofmt -w` on this file",
			})
		}

		af, parseErr := parser.ParseFile(fset, p, src, parser.ParseComments)
		if parseErr != nil || isGeneratedGo(af) {
			continue
		}
		isTest := strings.HasSuffix(p, "_test.go")

		for _, decl := range af.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			hasCtxParam, ctxIdx := findContextParam(fn.Type.Params)
			if hasCtxParam && ctxIdx > 0 {
				pos := fset.Position(fn.Pos())
				warns = append(warns, kiw.Diagnostic{
					File:    p,
					Line:    pos.Line,
					Col:     pos.Column,
					Message: fmt.Sprintf("[GO-CTX-001] %s has context.Context at parameter %d instead of first", fn.Name.Name, ctxIdx+1),
					Hint:    "place ctx context.Context as the first parameter",
				})
			}
			if fn.Body != nil {
				inspectGoFunc(fset, p, fn.Body, hasCtxParam, isTest, &warns)
			}
		}
	}
	return filesChecked, errs, warns, nil
}

func findContextParam(params *ast.FieldList) (bool, int) {
	if params == nil {
		return false, -1
	}
	idx := 0
	for _, field := range params.List {
		if isContextType(field.Type) {
			return true, idx
		}
		if len(field.Names) == 0 {
			idx++
		} else {
			idx += len(field.Names)
		}
	}
	return false, -1
}

func inspectGoFunc(fset *token.FileSet, file string, body *ast.BlockStmt, hasCtxParam, isTest bool, warns *[]kiw.Diagnostic) {
	loopDepth := 0
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.FuncLit:
			if node.Body != nil {
				inspectGoFunc(fset, file, node.Body, hasCtxParam, isTest, warns)
			}
			return false
		case *ast.ForStmt:
			loopDepth++
			if node.Body != nil {
				inspectGoLoopBody(fset, file, node.Body, hasCtxParam, isTest, loopDepth, warns)
			}
			loopDepth--
			return false
		case *ast.RangeStmt:
			loopDepth++
			if node.Body != nil {
				inspectGoLoopBody(fset, file, node.Body, hasCtxParam, isTest, loopDepth, warns)
			}
			loopDepth--
			return false
		case *ast.DeferStmt:
			if loopDepth > 0 {
				pos := fset.Position(node.Pos())
				*warns = append(*warns, kiw.Diagnostic{
					File:    file,
					Line:    pos.Line,
					Col:     pos.Column,
					Message: "[GO-LOOP-001] defer inside loop may hold resources until function returns",
					Hint:    "extract the loop body into a helper function or close resources explicitly",
				})
			}
		case *ast.IfStmt:
			checkEmptyErrBlock(fset, file, node, isTest, warns)
		case *ast.CallExpr:
			checkGoCall(fset, file, node, hasCtxParam, isTest, warns)
		}
		return true
	})
}

func inspectGoLoopBody(fset *token.FileSet, file string, body *ast.BlockStmt, hasCtxParam, isTest bool, loopDepth int, warns *[]kiw.Diagnostic) {
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.FuncLit:
			if node.Body != nil {
				inspectGoFunc(fset, file, node.Body, hasCtxParam, isTest, warns)
			}
			return false
		case *ast.DeferStmt:
			if loopDepth > 0 {
				pos := fset.Position(node.Pos())
				*warns = append(*warns, kiw.Diagnostic{
					File:    file,
					Line:    pos.Line,
					Col:     pos.Column,
					Message: "[GO-LOOP-001] defer inside loop may hold resources until function returns",
					Hint:    "extract the loop body into a helper function or close resources explicitly",
				})
			}
		case *ast.IfStmt:
			checkEmptyErrBlock(fset, file, node, isTest, warns)
		case *ast.CallExpr:
			checkGoCall(fset, file, node, hasCtxParam, isTest, warns)
		}
		return true
	})
}

func checkEmptyErrBlock(fset *token.FileSet, file string, ifst *ast.IfStmt, isTest bool, warns *[]kiw.Diagnostic) {
	if isTest || ifst.Body == nil || len(ifst.Body.List) != 0 {
		return
	}
	bin, ok := ifst.Cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return
	}
	id, ok := bin.X.(*ast.Ident)
	if !ok || id.Name != "err" {
		return
	}
	nilId, ok := bin.Y.(*ast.Ident)
	if !ok || nilId.Name != "nil" {
		return
	}
	pos := fset.Position(ifst.Pos())
	*warns = append(*warns, kiw.Diagnostic{
		File:    file,
		Line:    pos.Line,
		Col:     pos.Column,
		Message: "[GO-ERR-001] empty `if err != nil` block swallows error",
		Hint:    "return, wrap, log, or explicitly document why the error is ignored",
	})
}

func checkGoCall(fset *token.FileSet, file string, call *ast.CallExpr, hasCtxParam, isTest bool, warns *[]kiw.Diagnostic) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}

	// GO-STR-001: errors.New(fmt.Sprintf(...)) -> fmt.Errorf(...)
	if pkg.Name == "errors" && sel.Sel.Name == "New" && len(call.Args) == 1 {
		if inner, ok := call.Args[0].(*ast.CallExpr); ok {
			if isel, ok := inner.Fun.(*ast.SelectorExpr); ok {
				if ipkg, ok := isel.X.(*ast.Ident); ok && ipkg.Name == "fmt" && isel.Sel.Name == "Sprintf" {
					pos := fset.Position(call.Pos())
					*warns = append(*warns, kiw.Diagnostic{
						File:    file,
						Line:    pos.Line,
						Col:     pos.Column,
						Message: "[GO-STR-001] use fmt.Errorf(...) instead of errors.New(fmt.Sprintf(...))",
						Hint:    "replace errors.New(fmt.Sprintf(...)) with fmt.Errorf(...)",
					})
				}
			}
		}
	}

	// GO-STR-002: fmt.Sprintf("plain literal") with 1 arg and no '%' verbs
	if pkg.Name == "fmt" && sel.Sel.Name == "Sprintf" && len(call.Args) == 1 {
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING && !strings.Contains(lit.Value, "%") {
			pos := fset.Position(call.Pos())
			*warns = append(*warns, kiw.Diagnostic{
				File:    file,
				Line:    pos.Line,
				Col:     pos.Column,
				Message: "[GO-STR-002] redundant fmt.Sprintf with no format verbs",
				Hint:    "use the string literal directly",
			})
		}
	}

	// GO-CTX-002: context.Background()/TODO() inside a function that already accepts ctx.
	if !isTest && hasCtxParam && pkg.Name == "context" && (sel.Sel.Name == "Background" || sel.Sel.Name == "TODO") {
		pos := fset.Position(call.Pos())
		*warns = append(*warns, kiw.Diagnostic{
			File:    file,
			Line:    pos.Line,
			Col:     pos.Column,
			Message: fmt.Sprintf("[GO-CTX-002] context.%s() called in function that already receives context.Context", sel.Sel.Name),
			Hint:    "propagate the existing ctx parameter so cancellation and deadlines flow through",
		})
	}
}

func isContextType(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "context" && sel.Sel.Name == "Context"
}

func isGeneratedGo(af *ast.File) bool {
	for _, cg := range af.Comments {
		for _, c := range cg.List {
			if strings.Contains(c.Text, "Code generated") && strings.Contains(c.Text, "DO NOT EDIT") {
				return true
			}
		}
	}
	return false
}
