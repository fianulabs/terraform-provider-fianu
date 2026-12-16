// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package movetocore

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"
	db_vars "github.com/fianulabs/core/v2/external/db/variables"
	"github.com/fianulabs/core/v2/external/pkg/approvals"
	pkgvariables "github.com/fianulabs/core/v2/external/pkg/variables"
)

// TestCoreStillLacksRule asks core about every rule in this package. Each case
// fails when core starts enforcing the rule, or defaults the value differently,
// so a core-sync PR that changes either is classed breaking and a person
// deletes or reconciles the provider's copy. A case probes the IsValid or
// Validate method core declares on the type, so it starts checking by itself
// when core adds one.
func TestCoreStillLacksRule(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"CombineWith": func(t *testing.T) {
			group := func(c string) any {
				return &fianu_entities.PolicyAssetGroup{CombineWith: c, Asset: &fianu_entities.CriteriaAssetScope{Type: "repository"}}
			}
			requireCoreLacks(t, group("AND"), group("ANY"))
			rules := func(c string) *fianu_entities.Approvals {
				return &fianu_entities.Approvals{Rules: []fianu_entities.ApprovalRule{{
					ID: "r", Name: "r", Criteria: &fianu_entities.ApprovalCriteria{CombineWith: c},
					Action: fianu_entities.ApprovalAction{Type: fianu_entities.ApprovalActionAutoApprove},
				}}}
			}
			inControl := func(c string) any {
				return control(func(e *fianu_entities.Control) { e.Detail.Approvals = rules(c) })
			}
			requireCoreLacks(t, inControl("AND"), inControl("ANY"))
			// Core checks approvals on save with approvals.Validate, not Control.IsValid.
			requireCoreLacks(t,
				func() error { return approvals.Validate(rules("AND")) },
				func() error { return approvals.Validate(rules("ANY")) })
		},
		"ApprovalEnabled": func(t *testing.T) {
			a, err := fianu_entities.DecodeApprovals([]byte(`{"rules":[{"id":"r","name":"r"}]}`))
			if err != nil {
				t.Fatal(err)
			}
			c := control(func(e *fianu_entities.Control) { e.Detail.Approvals = a }).(*fianu_entities.Control)
			c.Defaults()
			if c.Detail.Approvals.Rules[0].Enabled {
				t.Error("core now defaults an approval rule's enabled to true. Delete ApprovalEnabled and its M1 entry.")
			}
		},
		"ProtectionLevel": func(t *testing.T) {
			// Core validates a gate through GateDetail, which validates each check.
			d := &fianu_entities.GateDetail{Checks: []fianu_entities.GateCheck{{}}}
			if d.Validate() != nil {
				return
			}
			level, got := string(d.Checks[0].ProtectionLevel), ProtectionLevel("")
			switch level {
			case got:
				t.Errorf("core now defaults an empty protectionLevel to %q. Delete ProtectionLevel and its M1 entry.", got)
			default:
				t.Errorf("core now accepts an empty protectionLevel and keeps %q, but the provider sends %q, so Terraform and `fianu console deploy` disagree.", level, got)
			}
		},
		"PathLength": func(t *testing.T) {
			requireCoreLacks(t, control(func(e *fianu_entities.Control) {}), control(func(e *fianu_entities.Control) { e.Path = strings.Repeat("p", 256) }))
		},
		"NameLength": func(t *testing.T) {
			requireCoreLacks(t, control(func(e *fianu_entities.Control) {}), control(func(e *fianu_entities.Control) { e.Name = strings.Repeat("n", 256) }))
		},
		"SamplingRate": func(t *testing.T) {
			rate := func(r float64) any {
				return platform(func(e *fianu_entities.Platform) {
					e.Detail.AuditPolicy = &fianu_entities.PlatformAuditPolicy{SamplingRate: r}
				})
			}
			requireCoreLacks(t, rate(0.5), rate(5))
		},
		"Domains": func(t *testing.T) {
			domains := func(d ...fianu_entities.InstanceDomain) any {
				return instance(func(e *fianu_entities.Instance) { e.Detail.Domains = d })
			}
			requireCoreLacks(t, domains(domain("https")), domains())
		},
		"EvaluationCaseType": func(t *testing.T) {
			kind := func(k pkgvariables.ControlResource) any {
				return control(func(e *fianu_entities.Control) {
					e.Detail.Evaluation = []fianu_entities.Case{{CaseBody: fianu_entities.CaseBody{Type: k}}}
				})
			}
			requireCoreLacks(t, kind(pkgvariables.CRRule), kind(pkgvariables.CRPolicy))
		},
		"Scheme": func(t *testing.T) {
			good, bad := domain("https"), domain("ftp")
			requireCoreLacks(t, &good, &bad)
		},
		"HTTPMethod": func(t *testing.T) {
			method := func(m string) any {
				return platform(func(e *fianu_entities.Platform) {
					e.Detail.HealthChecks = []fianu_entities.PlatformHealthCheck{{CheckKey: "k", HTTPMethod: m, EndpointTemplate: "/"}}
				})
			}
			requireCoreLacks(t, method("GET"), method("GETT"))
		},
		"OutputFormats": func(t *testing.T) {
			formats := func(f string) any {
				e := &fianu_entities.ReportTemplate{}
				e.UUID, e.Name, e.Path = "u", "n", "p"
				e.Detail.OutputFormats = []string{f}
				return e
			}
			requireCoreLacks(t, formats("pdf"), formats("docx"))
		},
		"Note": func(t *testing.T) {
			note := func(n string) any {
				return tool(func(e *fianu_entities.Tool) {
					e.Detail.Sources.Consumes = []fianu_entities.StandardEntityIODefinition{{Path: "p", Note: n}}
				})
			}
			requireCoreLacks(t, note(string(db_vars.NoteTypesOrigin)), note("bogus"))
		},
		"IntegrationType": func(t *testing.T) {
			kind := func(k string) any {
				return tool(func(e *fianu_entities.Tool) {
					e.Detail.Sources.Consumes = []fianu_entities.StandardEntityIODefinition{{
						Path: "p", Note: string(db_vars.NoteTypesOrigin), Integration: fianu_entities.StandardEntityIOIntegration{Type: &k},
					}}
				})
			}
			requireCoreLacks(t, kind(string(db_vars.EntityTypeTool)), kind("bogus"))
		},
	}

	for _, name := range exportedFuncs(t) {
		if cases[name] == nil {
			t.Errorf("movetocore.%s has no case here. Add one that fails when core gains the rule.", name)
		}
	}
	names := make([]string, 0, len(cases))
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		t.Run(n, cases[n])
	}
}

// requireCoreLacks fails when core treats bad differently from good, which
// means core now checks the rule. good and bad are entities, or funcs that
// call the core check. It passes when core declares no IsValid or Validate on
// the entity or its Detail, because then core cannot check anything yet.
func requireCoreLacks(t *testing.T, good, bad any) {
	t.Helper()
	g, ok := coreResult(good)
	if !ok {
		return
	}
	if g != nil {
		t.Fatalf("the probe is not valid to core, so it cannot show the rule: %v. Fix the probe.", g)
	}
	if b, _ := coreResult(bad); b != nil {
		t.Errorf("core now rejects the bad value: %v. Delete the provider's copy and its M1 entry.", b)
	}
}

// coreResult runs every core check on v: a func's result, or the IsValid or
// Validate method of v and of its Detail field, since core declares some on
// the Detail type, such as GateDetail.Validate.
func coreResult(v any) (error, bool) {
	targets := []any{v}
	if r := reflect.ValueOf(v); r.Kind() == reflect.Pointer && r.Elem().Kind() == reflect.Struct {
		if d := r.Elem().FieldByName("Detail"); d.IsValid() {
			targets = append(targets, d.Addr().Interface())
		}
	}
	var errs []error
	ok := false
	for _, x := range targets {
		switch x := x.(type) {
		case func() error:
			errs, ok = append(errs, x()), true
		case interface{ IsValid() error }:
			errs, ok = append(errs, x.IsValid()), true
		case interface{ Validate() error }:
			errs, ok = append(errs, x.Validate()), true
		}
	}
	return errors.Join(errs...), ok
}

func control(f func(*fianu_entities.Control)) any {
	e := &fianu_entities.Control{}
	e.UUID, e.Name, e.Path = "u", "n", "p"
	f(e)
	return e
}

func platform(f func(*fianu_entities.Platform)) any {
	e := &fianu_entities.Platform{}
	e.UUID, e.Name, e.Path = "u", "n", "p"
	e.Detail.PlatformType.UUID = "t"
	f(e)
	return e
}

func instance(f func(*fianu_entities.Instance)) any {
	e := &fianu_entities.Instance{}
	e.UUID, e.Name, e.Path = "u", "n", "p"
	e.Detail.PlatformUUID = "pl"
	f(e)
	return e
}

func tool(f func(*fianu_entities.Tool)) any {
	e := &fianu_entities.Tool{}
	e.UUID, e.Name, e.Path = "u", "n", "p"
	e.Detail.ToolVersion = "1"
	f(e)
	return e
}

func domain(scheme string) fianu_entities.InstanceDomain {
	return fianu_entities.InstanceDomain{Host: "h", Scheme: scheme, Designation: "api"}
}

// exportedFuncs lists the rules in every non-test file of this package, so a
// new rule without a case fails.
func exportedFuncs(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.IsExported() {
				out = append(out, fn.Name.Name)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no rules found in this package")
	}
	return out
}
