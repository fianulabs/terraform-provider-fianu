// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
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
	// ruleMethods are methods that hold provider-side validation, defaults or plan logic.
	ruleMethods = regexp.MustCompile(`^(ValidateConfig|ValidateResource|ConfigValidators|ModifyPlan|(Validate|PlanModify|Default)(String|Object|List|Int64|Int32|Float64|Float32|Bool|Map|Set|Number|Dynamic))$`)
	// coreHelpers may wrap core values without adding a value of their own.
	coreHelpers = map[string]bool{"string": true, "strs": true, "append": true}
)

// TestValidatorsComeFromCore fails on provider-side rules that the register in
// docs/provider-logic.md does not list. Each flagged site needs a
// `// provider-logic: <ID>` comment on the line above, naming a register row.
// An M1 marker must be in internal/movetocore.
// It flags:
//   - a call into a terraform-plugin-framework-validators package or a schema
//     default package, unless every argument is built only from core values;
//   - any other use of such a function, such as storing it in a variable;
//   - a OneOf whose arguments are core constants of one type, when core
//     declares more constants of that type than the call lists;
//   - a ValidateConfig, ValidateResource, ConfigValidators, ModifyPlan,
//     Validate<Type>, PlanModify<Type> or Default<Type> method.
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
	consts := newCoreConsts(t)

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
				if m[1] == "M1" && filepath.Base(filepath.Dir(p)) != "movetocore" {
					t.Errorf("%s: an M1 rule belongs in internal/movetocore, so every rule to move to core is in one place", pos)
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
		called := map[*ast.SelectorExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Recv != nil && ruleMethods.MatchString(n.Name.Name) {
					need(n, n.Name.Name+" method")
				}
			case *ast.CallExpr:
				name, ok := ruleCall(n, rules)
				if !ok {
					return true
				}
				called[n.Fun.(*ast.SelectorExpr)] = true
				switch {
				case wrapper(n, rules):
				case !fromCore(n, core):
					need(n, name+" with an argument that is not built only from core values")
				case consts.narrows(n, core.paths):
					need(n, name+" that lists fewer of a core type's constants than core declares")
				}
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && rules[x.Name] && !called[n] {
					need(n, x.Name+"."+n.Sel.Name+" used other than as a direct call")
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

// wrapper reports whether c has arguments and every one is itself a rule call,
// such as listvalidator.ValueStringsAre(stringvalidator.OneOf(...)). The inner
// calls are checked on their own. A call with no arguments is a rule itself.
func wrapper(c *ast.CallExpr, rules map[string]bool) bool {
	if len(c.Args) == 0 {
		return false
	}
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

// fromCore reports whether c has arguments and each is built only from core
// values: a selector on a core package, or string, strs or append over such
// values. A literal, a local name or any other call makes it provider-side.
func fromCore(c *ast.CallExpr, core coreImports) bool {
	if len(c.Args) == 0 {
		return false
	}
	for _, a := range c.Args {
		if !coreOnly(a, core) {
			return false
		}
	}
	return true
}

func coreOnly(e ast.Expr, core coreImports) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return coreOnly(e.X, core)
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		return ok && core.names[x.Name]
	case *ast.CallExpr:
		switch fn := e.Fun.(type) {
		case *ast.Ident:
			if !coreHelpers[fn.Name] {
				return false
			}
		case *ast.SelectorExpr:
			if !coreOnly(fn, core) {
				return false
			}
		default:
			return false
		}
		for _, a := range e.Args {
			if !coreOnly(a, core) {
				return false
			}
		}
		return true
	}
	return false
}

type coreImports struct {
	names map[string]bool   // local name of each core import
	paths map[string]string // local name -> import path
}

// importNames returns the file's core imports, and the local names of its
// validator and schema default imports.
func importNames(f *ast.File) (coreImports, map[string]bool) {
	core := coreImports{names: map[string]bool{}, paths: map[string]string{}}
	rules := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		isCore := strings.HasPrefix(p, corePrefix)
		isRule := strings.HasPrefix(p, "github.com/hashicorp/terraform-plugin-framework-validators/") ||
			strings.HasPrefix(p, "github.com/hashicorp/terraform-plugin-framework/resource/schema/") && strings.HasSuffix(p, "default")
		if !isCore && !isRule {
			continue
		}
		name := ""
		if imp.Name != nil {
			name = imp.Name.Name
		} else {
			// shortcut: guesses the package name from the path; give the import an alias if the guess is wrong.
			elems := strings.Split(p, "/")
			name = elems[len(elems)-1]
			if versionElem.MatchString(name) {
				name = elems[len(elems)-2]
			}
		}
		if isCore {
			core.names[name] = true
			core.paths[name] = p
		} else {
			rules[name] = true
		}
	}
	return core, rules
}

// coreConsts maps a core package import path to its constants' type names.
type coreConsts struct {
	dir   string
	types map[string]map[string]string
}

func newCoreConsts(t *testing.T) *coreConsts {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/fianulabs/core/v2").Output()
	if err != nil {
		t.Fatalf("go list core module: %v", err)
	}
	return &coreConsts{dir: strings.TrimSpace(string(out)), types: map[string]map[string]string{}}
}

// narrows reports whether c lists only string(<core pkg>.<Const>) arguments of
// one type, and core declares more constants of that type.
func (cc *coreConsts) narrows(c *ast.CallExpr, paths map[string]string) bool {
	var pkg, typ string
	listed := map[string]bool{}
	for _, a := range c.Args {
		conv, ok := a.(*ast.CallExpr)
		if !ok || len(conv.Args) != 1 {
			return false
		}
		sel, ok := conv.Args[0].(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || paths[x.Name] == "" {
			return false
		}
		types := cc.load(paths[x.Name])
		if pkg != "" && (pkg != paths[x.Name] || typ != types[sel.Sel.Name]) {
			return false
		}
		pkg, typ = paths[x.Name], types[sel.Sel.Name]
		listed[sel.Sel.Name] = true
	}
	if typ == "" {
		return false
	}
	for name, ty := range cc.types[pkg] {
		if ty == typ && !listed[name] {
			return true
		}
	}
	return false
}

// load parses a core package and returns const name -> declared type name.
func (cc *coreConsts) load(importPath string) map[string]string {
	if m, ok := cc.types[importPath]; ok {
		return m
	}
	m := map[string]string{}
	cc.types[importPath] = m
	rel := strings.TrimPrefix(importPath, "github.com/fianulabs/core/v2/")
	dir := filepath.Join(cc.dir, rel)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return m
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			last := ""
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec)
				switch {
				case vs.Type != nil:
					last = ""
					if id, ok := vs.Type.(*ast.Ident); ok {
						last = id.Name
					}
				case len(vs.Values) > 0:
					last = "" // an untyped constant
				}
				for _, n := range vs.Names {
					m[n.Name] = last
				}
			}
		}
	}
	return m
}
