// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package schemadump

import (
	"encoding/json"
	"testing"
)

var (
	str    = json.RawMessage(`"string"`)
	single = json.RawMessage(`"nested:single"`)
)

// base builds a fresh dump on every call so rows can mutate it freely.
func base() Dump {
	return Dump{
		Provider: Schema{"host": {Type: str, Optional: true}},
		Resources: map[string]Schema{"fianu_x": {
			"a":   {Type: str, Optional: true, Enum: []string{"p", "q"}, Validators: []string{"v1"}},
			"r":   {Type: str, Required: true},
			"n":   {Type: single, Optional: true},
			"n.c": {Type: str, Optional: true},
			"d":   {Type: str, Optional: true, Computed: true, Default: "value defaults to AND"},
		}},
		DataSources: map[string]Schema{"fianu_x": {"key": {Type: str, Required: true}}},
		Actions:     map[string]Schema{},
	}
}

func TestClassify(t *testing.T) {
	res := func(d *Dump) Schema { return d.Resources["fianu_x"] }
	set := func(d *Dump, path string, f func(*Attr)) {
		a := res(d)[path]
		f(&a)
		res(d)[path] = a
	}
	tests := []struct {
		name string
		mut  func(*Dump)
		want Class
	}{
		{"identical", func(*Dump) {}, Patch},
		{"resource added", func(d *Dump) { d.Resources["fianu_y"] = Schema{} }, Minor},
		{"attribute added optional", func(d *Dump) { res(d)["b"] = Attr{Type: str, Optional: true} }, Minor},
		{"attribute added computed", func(d *Dump) { res(d)["b"] = Attr{Type: str, Computed: true} }, Minor},
		{"resource removed", func(d *Dump) { delete(d.Resources, "fianu_x") }, Breaking},
		{"attribute removed", func(d *Dump) { delete(res(d), "a") }, Breaking},
		{"attribute added required", func(d *Dump) { res(d)["b"] = Attr{Type: str, Required: true} }, Breaking},
		{"optional became required", func(d *Dump) { set(d, "a", func(a *Attr) { a.Optional, a.Required = false, true }) }, Breaking},
		{"required became optional", func(d *Dump) { set(d, "r", func(a *Attr) { a.Optional, a.Required = true, false }) }, Minor},
		{"leaf type changed", func(d *Dump) { set(d, "a", func(a *Attr) { a.Type = json.RawMessage(`"number"`) }) }, Breaking},
		{"nesting mode changed", func(d *Dump) { set(d, "n", func(a *Attr) { a.Type = json.RawMessage(`"nested:list"`) }) }, Breaking},
		{"replacement turned on", func(d *Dump) { set(d, "a", func(a *Attr) { a.RequiresReplace = true }) }, Breaking},
		{"enum value added", func(d *Dump) { set(d, "a", func(a *Attr) { a.Enum = []string{"p", "q", "r"} }) }, Minor},
		{"enum constraint removed entirely", func(d *Dump) { set(d, "a", func(a *Attr) { a.Enum = nil }) }, Minor},
		{"enum value removed", func(d *Dump) { set(d, "a", func(a *Attr) { a.Enum = []string{"p"} }) }, Breaking},
		{"default added", func(d *Dump) { set(d, "a", func(a *Attr) { a.Default = "value defaults to x" }) }, Breaking},
		{"default removed", func(d *Dump) { set(d, "d", func(a *Attr) { a.Default = "" }) }, Breaking},
		{"default changed", func(d *Dump) { set(d, "d", func(a *Attr) { a.Default = "value defaults to OR" }) }, Breaking},
		{"validator added", func(d *Dump) { set(d, "a", func(a *Attr) { a.Validators = []string{"v1", "v2"} }) }, Breaking},
		{"validator changed", func(d *Dump) { set(d, "a", func(a *Attr) { a.Validators = []string{"v1 tighter"} }) }, Breaking},
		{"validator removed", func(d *Dump) { set(d, "a", func(a *Attr) { a.Validators = nil }) }, Minor},
		{"deprecation added", func(d *Dump) { set(d, "a", func(a *Attr) { a.Deprecated = true }) }, Minor},
		{"child added under nested attribute", func(d *Dump) { res(d)["n.e"] = Attr{Type: str, Optional: true} }, Minor},
		{"required child under new optional parent", func(d *Dump) {
			res(d)["m"] = Attr{Type: single, Optional: true}
			res(d)["m.k"] = Attr{Type: str, Required: true}
		}, Minor},
		{"minor plus breaking", func(d *Dump) {
			res(d)["b"] = Attr{Type: str, Optional: true}
			delete(res(d), "a")
		}, Breaking},
		{"data source attribute removed", func(d *Dump) { delete(d.DataSources["fianu_x"], "key") }, Breaking},
		{"provider attribute added required", func(d *Dump) { d.Provider["org"] = Attr{Type: str, Required: true} }, Breaking},
		{"optional became computed only", func(d *Dump) { set(d, "a", func(a *Attr) { a.Optional, a.Computed = false, true }) }, Breaking},
		{"sensitive turned on", func(d *Dump) { set(d, "a", func(a *Attr) { a.Sensitive = true }) }, Minor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := base()
			tt.mut(&n)
			got, reasons := Classify(base(), n)
			if got != tt.want {
				t.Errorf("Classify = %s, want %s; reasons %q", got, tt.want, reasons)
			}
			if got != Patch && len(reasons) == 0 {
				t.Error("no reasons for a non-patch change")
			}
		})
	}

	// The one row whose old side differs from base.
	t.Run("replacement turned off", func(t *testing.T) {
		o := base()
		set(&o, "a", func(a *Attr) { a.RequiresReplace = true })
		if got, reasons := Classify(o, base()); got != Minor {
			t.Errorf("Classify = %s, want minor; reasons %q", got, reasons)
		}
	})
}
