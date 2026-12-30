package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMessagesAreASCII checks that the messages Featherlight prints itself
// (string literals given to fmt's print functions and io.WriteString) are
// plain ASCII, so they show correctly on every console, including the
// Windows 7 one with a raster font and code page 437 or 850. Claude's
// replies, which can contain anything, are handled by fallbackText instead.
func TestMessagesAreASCII(t *testing.T) {
	var files []string
	for _, dir := range []string{".", "../config", "../models", "../api", "../attach", "../web"} {
		m, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range m {
			if !strings.HasSuffix(f, "_test.go") {
				files = append(files, f)
			}
		}
	}
	if len(files) < 10 {
		t.Fatalf("found only %d files", len(files))
	}
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !printsText(call) {
				return true
			}
			for _, a := range call.Args {
				ast.Inspect(a, func(n ast.Node) bool {
					lit, ok := n.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						return true
					}
					for _, r := range s {
						if r > 0x7e {
							t.Errorf("%s: message has the non-ASCII character %q: %s", fset.Position(lit.Pos()), r, lit.Value)
							break
						}
					}
					return true
				})
			}
			return true
		})
	}
}

func printsText(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	switch pkg.Name {
	case "fmt":
		return strings.Contains(sel.Sel.Name, "print") || strings.Contains(sel.Sel.Name, "Print") || sel.Sel.Name == "Errorf"
	case "io":
		return sel.Sel.Name == "WriteString"
	case "errors":
		return sel.Sel.Name == "New"
	}
	return false
}
