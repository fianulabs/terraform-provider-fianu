// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package movetocore

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"

	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"
	db_vars "github.com/fianulabs/core/v2/external/db/variables"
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
			rule := func(c string) any {
				return control(func(e *fianu_entities.Control) {
					e.Detail.Approvals = &fianu_entities.Approvals{Rules: []fianu_entities.ApprovalRule{{
						ID: "r", Name: "r", Criteria: &fianu_entities.ApprovalCriteria{CombineWith: c},
					}}}
				})
			}
			requireCoreLacks(t, rule("AND"), rule("ANY"))
		},
		"ApprovalEnabled": func(t *testing.T) {
			a, err := fianu_entities.DecodeApprovals([]byte(`{"rules":[{"id":"r","name":"r"}]}`))
			if err != nil {
				t.Fatal(err)
			}
			if a.Rules[0].Enabled {
				t.Error("core now defaults an approval rule's enabled to true. Delete ApprovalEnabled and its M1 entry.")
			}
		},
		"ProtectionLevel": func(t *testing.T) {
			c := fianu_entities.GateCheck{}
			if c.Validate() != nil {
				return
			}
			if got := ProtectionLevel(""); string(c.ProtectionLevel) == got {
				t.Errorf("core now defaults an empty protectionLevel to %q. Delete ProtectionLevel and its M1 entry.", got)
			} else {
				t.Errorf("core now defaults an empty protectionLevel to %q, but the provider sends %q, so Terraform and `fianu console deploy` disagree.", c.ProtectionLevel, got)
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
// means core now checks the rule. It passes when core declares no IsValid or
// Validate on the type, because then core cannot check anything yet.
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

func coreResult(v any) (error, bool) {
	switch x := v.(type) {
	case interface{ IsValid() error }:
		return x.IsValid(), true
	case interface{ Validate() error }:
		return x.Validate(), true
	}
	return nil, false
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

// exportedFuncs lists the rules in movetocore.go, so a new rule without a case fails.
func exportedFuncs(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "movetocore.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.IsExported() {
			out = append(out, fn.Name.Name)
		}
	}
	if len(out) == 0 {
		t.Fatal(fmt.Errorf("no rules found in movetocore.go"))
	}
	return out
}
