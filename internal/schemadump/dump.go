// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Package schemadump flattens the provider's framework schemas into a stable
// JSON document, and classifies the difference between two such documents as
// a patch, minor, or breaking change.
package schemadump

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

type Attr struct {
	Type            json.RawMessage `json:"type"` // leaf: tftypes JSON, e.g. "string"; nested: "nested:single|list|set|map"
	Required        bool            `json:"required,omitempty"`
	Optional        bool            `json:"optional,omitempty"`
	Computed        bool            `json:"computed,omitempty"`
	Sensitive       bool            `json:"sensitive,omitempty"`
	Deprecated      bool            `json:"deprecated,omitempty"`
	RequiresReplace bool            `json:"requires_replace,omitempty"`
	Enum            []string        `json:"enum,omitempty"`
	Default         string          `json:"default,omitempty"`     // the default's Description(ctx)
	Validators      []string        `json:"validators,omitempty"`  // sorted descriptions, enum validators excluded
	CustomType      string          `json:"custom_type,omitempty"` // Go type of CustomType; it can reject values the base type accepts
}

type Schema map[string]Attr // dotted attribute path → Attr

type Dump struct {
	Provider    Schema            `json:"provider"`
	Resources   map[string]Schema `json:"resources"`
	DataSources map[string]Schema `json:"data_sources"`
	Actions     map[string]Schema `json:"actions"`
}

const (
	replaceMarker = "destroy and recreate the resource"
	enumMarker    = "value must be one of: "
	// What listvalidator.ValueStringsAre prefixes to its element validators.
	elementPrefix = "element value must satisfy all validations:"
)

var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

type describer interface {
	Description(context.Context) string
}

func Build(ctx context.Context, p provider.Provider) (Dump, error) {
	var meta provider.MetadataResponse
	p.Metadata(ctx, provider.MetadataRequest{}, &meta)

	d := Dump{
		Resources:   map[string]Schema{},
		DataSources: map[string]Schema{},
		Actions:     map[string]Schema{},
	}

	var ps provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &ps)
	s, err := schemaOf(ctx, "provider", ps.Diagnostics, ps.Schema)
	if err != nil {
		return Dump{}, err
	}
	d.Provider = s

	for _, f := range p.Resources(ctx) {
		r := f()
		var m resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: meta.TypeName}, &m)
		var sr resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sr)
		if d.Resources[m.TypeName], err = schemaOf(ctx, m.TypeName, sr.Diagnostics, sr.Schema); err != nil {
			return Dump{}, err
		}
	}

	for _, f := range p.DataSources(ctx) {
		ds := f()
		var m datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: meta.TypeName}, &m)
		var sr datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
		if d.DataSources[m.TypeName], err = schemaOf(ctx, m.TypeName, sr.Diagnostics, sr.Schema); err != nil {
			return Dump{}, err
		}
	}

	if pa, ok := p.(provider.ProviderWithActions); ok {
		for _, f := range pa.Actions(ctx) {
			a := f()
			var m action.MetadataResponse
			a.Metadata(ctx, action.MetadataRequest{ProviderTypeName: meta.TypeName}, &m)
			var sr action.SchemaResponse
			a.Schema(ctx, action.SchemaRequest{}, &sr)
			if d.Actions[m.TypeName], err = schemaOf(ctx, m.TypeName, sr.Diagnostics, sr.Schema); err != nil {
				return Dump{}, err
			}
		}
	}
	return d, nil
}

func Write(w io.Writer, d Dump) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func Read(r io.Reader) (Dump, error) {
	var d Dump
	err := json.NewDecoder(r).Decode(&d)
	return d, err
}

func schemaOf(ctx context.Context, name string, diags diag.Diagnostics, s any) (Schema, error) {
	if diags.HasError() {
		return nil, fmt.Errorf("%s schema: %v", name, diags.Errors())
	}
	out := Schema{}
	if err := walk(ctx, out, "", reflect.ValueOf(s)); err != nil {
		return nil, fmt.Errorf("%s schema: %w", name, err)
	}
	return out, nil
}

// walk reads the Attributes and Blocks fields by reflection, so one walker
// serves the resource, data source, action, and provider schema packages.
func walk(ctx context.Context, out Schema, prefix string, v reflect.Value) error {
	for _, field := range []string{"Attributes", "Blocks"} {
		m := v.FieldByName(field)
		if !m.IsValid() || m.Kind() != reflect.Map {
			continue
		}
		for _, k := range m.MapKeys() {
			path := prefix + k.String()
			a := m.MapIndex(k).Elem() // interface → concrete struct
			attr, err := attrOf(ctx, a)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			out[path] = attr
			child := a
			if obj := a.FieldByName("NestedObject"); obj.IsValid() {
				child = obj
				// Object-level validators, such as ExactlyOneOf, constrain the parent.
				attr.Validators = append(attr.Validators, descriptions(ctx, obj.FieldByName("Validators"))...)
				sort.Strings(attr.Validators)
				out[path] = attr
			}
			if err := walk(ctx, out, path+".", child); err != nil {
				return err
			}
		}
	}
	return nil
}

func attrOf(ctx context.Context, v reflect.Value) (Attr, error) {
	a := Attr{
		Required:   boolField(v, "Required"),
		Optional:   boolField(v, "Optional"),
		Computed:   boolField(v, "Computed"),
		Sensitive:  boolField(v, "Sensitive"),
		Deprecated: stringField(v, "DeprecationMessage") != "",
	}
	if ct := v.FieldByName("CustomType"); ct.IsValid() && !ct.IsNil() {
		a.CustomType = fmt.Sprintf("%T", ct.Interface())
	}

	// Nested attributes record only the nesting mode, so a new child shows as
	// one added attribute instead of a changed object type. Blocks get their
	// own prefix: HCL writes a block and a nested attribute differently.
	name := v.Type().Name()
	if i := strings.Index(name, "Nested"); i > 0 && strings.HasSuffix(name, "NestedAttribute") {
		a.Type = json.RawMessage(strconv.Quote("nested:" + strings.ToLower(name[:i])))
	} else if i > 0 && strings.HasSuffix(name, "NestedBlock") {
		a.Type = json.RawMessage(strconv.Quote("block:" + strings.ToLower(name[:i])))
	} else {
		typed, ok := v.Interface().(interface{ GetType() attr.Type })
		if !ok {
			return Attr{}, fmt.Errorf("unsupported attribute kind %s", v.Type())
		}
		b, err := json.Marshal(typed.GetType().TerraformType(ctx))
		if err != nil {
			return Attr{}, err
		}
		a.Type = b
	}

	for _, desc := range descriptions(ctx, v.FieldByName("PlanModifiers")) {
		if strings.Contains(desc, replaceMarker) {
			a.RequiresReplace = true
		}
	}

	for _, desc := range descriptions(ctx, v.FieldByName("Validators")) {
		i := strings.Index(desc, enumMarker)
		if i < 0 {
			a.Validators = append(a.Validators, desc)
			continue
		}
		rest := desc[i+len(enumMarker):]
		end := strings.Index(rest, "]")
		if end < 0 {
			a.Validators = append(a.Validators, desc)
			continue
		}
		for _, q := range quoted.FindAllString(rest[:end], -1) {
			s, err := strconv.Unquote(q)
			if err != nil {
				return Attr{}, fmt.Errorf("enum value %s: %w", q, err)
			}
			a.Enum = append(a.Enum, s)
		}
		// Keep the other checks a ValueStringsAre shares with the enum, without
		// the enum values, so a new value still reads as minor.
		if left := strings.TrimSpace(desc[:i] + rest[end+1:]); left != "" && left != elementPrefix {
			a.Validators = append(a.Validators, left)
		}
	}
	sort.Strings(a.Enum)
	sort.Strings(a.Validators)

	if dv := v.FieldByName("Default"); dv.IsValid() && !dv.IsNil() {
		if d, ok := dv.Interface().(describer); ok {
			a.Default = d.Description(ctx)
		}
	}
	return a, nil
}

func descriptions(ctx context.Context, slice reflect.Value) []string {
	if !slice.IsValid() || slice.Kind() != reflect.Slice {
		return nil
	}
	out := make([]string, 0, slice.Len())
	for i := range slice.Len() {
		if d, ok := slice.Index(i).Interface().(describer); ok {
			out = append(out, d.Description(ctx))
		}
	}
	return out
}

func boolField(v reflect.Value, name string) bool {
	f := v.FieldByName(name)
	return f.IsValid() && f.Kind() == reflect.Bool && f.Bool()
}

func stringField(v reflect.Value, name string) string {
	f := v.FieldByName(name)
	if !f.IsValid() || f.Kind() != reflect.String {
		return ""
	}
	return f.String()
}
