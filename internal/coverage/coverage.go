// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Package coverage checks that every JSON key a core entity struct emits is
// either exposed as a Terraform attribute or omitted with a written reason, so
// a new core field can never merge silently.
package coverage

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/fianulabs/terraform-provider-fianu/internal/schemadump"
)

// Envelope is the File section that holds the shared StandardEntity keys once.
const Envelope = "_envelope"

// File maps resource → core key path → "tf:<attr path>" | "omit:<reason>".
type File map[string]map[string]string

var rawMessage = reflect.TypeFor[json.RawMessage]()

// CoreKeys returns the sorted dotted JSON paths t marshals to. Keys of the
// shared StandardEntity envelope, other than detail, are prefixed "_envelope.".
func CoreKeys(t reflect.Type) []string {
	set := map[string]bool{}
	walk(t, "", set, map[reflect.Type]bool{})
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func walk(t reflect.Type, prefix string, out map[string]bool, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		if t == rawMessage {
			break
		}
		t = t.Elem()
	}
	if t.Kind() == reflect.Map && t != rawMessage {
		// A map of structs keeps its value's keys under the map's own path,
		// as the schema dump flattens map nested attributes.
		if v := deref(t.Elem()); v.Kind() == reflect.Struct && hasFields(v) {
			walk(v, prefix, out, seen)
			return
		}
	}
	if t.Kind() != reflect.Struct || !hasFields(t) || seen[t] {
		if prefix != "" {
			out[strings.TrimSuffix(prefix, ".")] = true
		}
		return
	}
	seen[t] = true
	defer delete(seen, t)

	envelope := prefix == "" && strings.HasPrefix(t.Name(), "StandardEntity[")
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" || !f.IsExported() && !f.Anonymous {
			continue
		}
		if f.Anonymous && name == "" && deref(f.Type).Kind() == reflect.Struct {
			walk(deref(f.Type), prefix, out, seen)
			continue
		}
		if name == "" {
			name = f.Name
		}
		p := prefix
		if envelope && name != "detail" {
			p = Envelope + "."
		}
		walk(f.Type, p+name+".", out, seen)
	}
}

func deref(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// hasFields is false for structs like time.Time that marshal as one value.
func hasFields(t reflect.Type) bool {
	for i := range t.NumField() {
		if t.Field(i).IsExported() || t.Field(i).Anonymous {
			return true
		}
	}
	return false
}

// Keys returns the core key paths one File section must cover. The envelope
// section holds the keys every StandardEntity shares.
func Keys(resource string) []string {
	if resource == Envelope {
		set := map[string]bool{}
		for _, v := range Types {
			for _, k := range CoreKeys(reflect.TypeOf(v)) {
				if rest, ok := strings.CutPrefix(k, Envelope+"."); ok {
					set[rest] = true
				}
			}
		}
		out := make([]string, 0, len(set))
		for k := range set {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	v, ok := Types[resource]
	if !ok {
		return nil
	}
	var out []string
	for _, k := range CoreKeys(reflect.TypeOf(v)) {
		if !strings.HasPrefix(k, Envelope+".") {
			out = append(out, k)
		}
	}
	return out
}

// Schemas returns the dumped schemas a section's tf: targets must exist in:
// every envelope-bearing resource for the envelope, else the resource itself.
func Schemas(resource string, d schemadump.Dump) map[string]schemadump.Schema {
	if resource != Envelope {
		return map[string]schemadump.Schema{resource: d.Resources[resource]}
	}
	out := map[string]schemadump.Schema{}
	for r, v := range Types {
		for _, k := range CoreKeys(reflect.TypeOf(v)) {
			if strings.HasPrefix(k, Envelope+".") {
				out[r] = d.Resources[r]
				break
			}
		}
	}
	return out
}

// Missing returns one "<resource> <key>: <problem>" line per gap between f
// and the core structs in Types, sorted.
func Missing(f File, d schemadump.Dump) []string {
	var out []string
	sections := make([]string, 0, 1+len(Types))
	sections = append(sections, Envelope)
	for r := range Types {
		sections = append(sections, r)
	}
	for r := range f {
		if r != Envelope && Types[r] == nil {
			out = append(out, fmt.Sprintf("%s *: no such resource in coverage.Types", r))
		}
	}
	for _, r := range sections {
		want := map[string]bool{}
		for _, k := range Keys(r) {
			want[k] = true
			if _, ok := f[r][k]; !ok {
				out = append(out, fmt.Sprintf("%s %s: no entry", r, k))
			}
		}
		schemas := Schemas(r, d)
		for k, v := range f[r] {
			if !want[k] {
				out = append(out, fmt.Sprintf("%s %s: stale entry, core has no such key", r, k))
				continue
			}
			if p := problem(v, schemas); p != "" {
				out = append(out, fmt.Sprintf("%s %s: %s", r, k, p))
			}
		}
	}
	sort.Strings(out)
	return out
}

func problem(v string, schemas map[string]schemadump.Schema) string {
	if reason, ok := strings.CutPrefix(v, "omit:"); ok {
		switch strings.TrimSpace(reason) {
		case "":
			return "omit needs a reason"
		case "TODO":
			return "omit:TODO needs a real reason"
		}
		return ""
	}
	attr, ok := strings.CutPrefix(v, "tf:")
	if !ok {
		return fmt.Sprintf("%q is neither tf:<attr> nor omit:<reason>", v)
	}
	var lacking []string
	for r, s := range schemas {
		if _, ok := s[attr]; !ok {
			lacking = append(lacking, r)
		}
	}
	if len(lacking) == 0 {
		return ""
	}
	sort.Strings(lacking)
	return fmt.Sprintf("tf:%s not in schema of %s", attr, strings.Join(lacking, ", "))
}
