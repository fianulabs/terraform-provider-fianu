// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const corePrefix = "github.com/fianulabs/core/"

var (
	registerRow = regexp.MustCompile(`(?m)^\| \*\*([A-Z][0-9]+)\*\* \|[^|]*\| ([^|]*)\|`)
	markerRe    = regexp.MustCompile(`^//\s*provider-logic:\s*(\S+)\s*$`)
	versionElem = regexp.MustCompile(`^v[0-9]+$`)
)

// TestValidatorsComeFromCore fails on provider-only validation that the
// register in docs/provider-logic.md does not list as Keep. It flags a
// stringvalidator.OneOf with a string literal or a spread that never touches
// a core package, and every ValidateConfig method. Each needs a
// `// provider-logic: <ID>` comment on the line above.
func TestValidatorsComeFromCore(t *testing.T) {
	raw, err := os.ReadFile("../../docs/provider-logic.md")
	if err != nil {
		t.Fatal(err)
	}
	keep := map[string]bool{}
	for _, m := range registerRow.FindAllStringSubmatch(string(raw), -1) {
		keep[m[1]] = strings.HasPrefix(strings.TrimSpace(m[2]), "Keep")
	}
	if len(keep) == 0 {
		t.Fatal("docs/provider-logic.md has no `| **<ID>** |` rows")
	}

	err = filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return err
		}

		markers := map[int]string{}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				m := markerRe.FindStringSubmatch(c.Text)
				if m == nil {
					continue
				}
				pos := fset.Position(c.Pos())
				markers[pos.Line] = m[1]
				if isKeep, ok := keep[m[1]]; !ok || !isKeep {
					t.Errorf("%s: marker %s is not a Keep entry in docs/provider-logic.md", pos, m[1])
				}
			}
		}
		need := func(n ast.Node, what string) {
			pos := fset.Position(n.Pos())
			if _, ok := markers[pos.Line-1]; !ok {
				t.Errorf("%s: %s has no `// provider-logic: <ID>` marker on the line above", pos, what)
			}
		}

		core := coreImportNames(f)
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Recv != nil && n.Name.Name == "ValidateConfig" {
					need(n, "ValidateConfig method")
				}
			case *ast.CallExpr:
				if isOneOf(n) && handTyped(n, core) {
					need(n, "hand-typed stringvalidator.OneOf")
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func isOneOf(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "OneOf" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "stringvalidator"
}

func handTyped(c *ast.CallExpr, core map[string]bool) bool {
	for _, a := range c.Args {
		if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			return true
		}
	}
	return c.Ellipsis.IsValid() && !refersTo(c.Args[len(c.Args)-1], core)
}

// refersTo reports whether e selects anything from one of the named packages.
func refersTo(e ast.Expr, pkgs map[string]bool) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && pkgs[x.Name] {
				found = true
			}
		}
		return !found
	})
	return found
}

// coreImportNames returns the local names of the file's core imports.
func coreImportNames(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if !strings.HasPrefix(p, corePrefix) {
			continue
		}
		if imp.Name != nil {
			out[imp.Name.Name] = true
			continue
		}
		// shortcut: guesses the package name from the path; give the import an alias if the guess is wrong.
		elems := strings.Split(p, "/")
		name := elems[len(elems)-1]
		if versionElem.MatchString(name) {
			name = elems[len(elems)-2]
		}
		out[name] = true
	}
	return out
}
