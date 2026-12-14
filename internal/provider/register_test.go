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

// ruleMethods are methods that hold provider-side validation, defaults or plan logic.
var ruleMethods = regexp.MustCompile(`^(ValidateConfig|ModifyPlan|Validate(String|Object|List|Int64|Float64|Bool|Map|Set|Number|Dynamic))$`)

var (
	registerRow = regexp.MustCompile(`(?m)^\| \*\*([A-Z][0-9]+)\*\* \|[^|]*\| ([^|]*)\|`)
	markerRe    = regexp.MustCompile(`^//\s*provider-logic:\s*(\S+)\s*$`)
	versionElem = regexp.MustCompile(`^v[0-9]+$`)
)

// TestValidatorsComeFromCore fails on provider-side rules that the register in
// docs/provider-logic.md does not list. It flags every call into a
// terraform-plugin-framework-validators package or a schema default package
// with an argument that does not refer to a core package, and every
// ValidateConfig, ModifyPlan or Validate<Type> method. Each needs a
// `// provider-logic: <ID>` comment on the line above, naming a register row.
func TestValidatorsComeFromCore(t *testing.T) {
	raw, err := os.ReadFile("../../docs/provider-logic.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]bool{}
	for _, m := range registerRow.FindAllStringSubmatch(string(raw), -1) {
		rows[m[1]] = true
	}
	if len(rows) == 0 {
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
				if !rows[m[1]] {
					t.Errorf("%s: marker %s is not a row in docs/provider-logic.md", pos, m[1])
				}
			}
		}
		need := func(n ast.Node, what string) {
			pos := fset.Position(n.Pos())
			if _, ok := markers[pos.Line-1]; !ok {
				t.Errorf("%s: %s has no `// provider-logic: <ID>` marker on the line above", pos, what)
			}
		}

		core, rules := importNames(f)
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Recv != nil && ruleMethods.MatchString(n.Name.Name) {
					need(n, n.Name.Name+" method")
				}
			case *ast.CallExpr:
				if name, ok := ruleCall(n, rules); ok && !wrapper(n, rules) && !fromCore(n, core) {
					need(n, name+" with an argument that is not from core")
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

// ruleCall reports whether c calls a function of a validator or default
// package, and returns its name, such as "int64validator.Between".
func ruleCall(c *ast.CallExpr, rules map[string]bool) (string, bool) {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok || !rules[x.Name] {
		return "", false
	}
	return x.Name + "." + sel.Sel.Name, true
}

// wrapper reports whether every argument of c is itself a rule call, such as
// listvalidator.ValueStringsAre(stringvalidator.OneOf(...)). The inner calls
// are checked on their own.
func wrapper(c *ast.CallExpr, rules map[string]bool) bool {
	for _, a := range c.Args {
		inner, ok := a.(*ast.CallExpr)
		if !ok {
			return false
		}
		if _, ok := ruleCall(inner, rules); !ok {
			return false
		}
	}
	return true
}

// fromCore reports whether every argument of c refers to a core package and
// holds no literal, so append([]string{"x"}, core...) is not from core.
func fromCore(c *ast.CallExpr, core map[string]bool) bool {
	for _, a := range c.Args {
		if !refersTo(a, core) || hasLiteral(a) {
			return false
		}
	}
	return true
}

func hasLiteral(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if _, ok := n.(*ast.BasicLit); ok {
			found = true
		}
		return !found
	})
	return found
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

// importNames returns the local names of the file's core imports, and of its
// validator and schema default imports.
func importNames(f *ast.File) (core, rules map[string]bool) {
	core, rules = map[string]bool{}, map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		var into map[string]bool
		switch {
		case strings.HasPrefix(p, corePrefix):
			into = core
		case strings.HasPrefix(p, "github.com/hashicorp/terraform-plugin-framework-validators/"),
			strings.HasPrefix(p, "github.com/hashicorp/terraform-plugin-framework/resource/schema/") && strings.HasSuffix(p, "default"):
			into = rules
		default:
			continue
		}
		if imp.Name != nil {
			into[imp.Name.Name] = true
			continue
		}
		// shortcut: guesses the package name from the path; give the import an alias if the guess is wrong.
		elems := strings.Split(p, "/")
		name := elems[len(elems)-1]
		if versionElem.MatchString(name) {
			name = elems[len(elems)-2]
		}
		into[name] = true
	}
	return core, rules
}
