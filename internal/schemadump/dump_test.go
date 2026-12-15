// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package schemadump

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	fianuprovider "github.com/fianulabs/terraform-provider-fianu/internal/provider"
)

type fakeProvider struct{ extraChild bool }

func (p fakeProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "fake"
}

func (fakeProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {}

func (fakeProvider) Configure(context.Context, provider.ConfigureRequest, *provider.ConfigureResponse) {
}

func (fakeProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }

func (p fakeProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return fakeResource(p) }}
}

type fakeResource struct{ extraChild bool }

func (fakeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_thing"
}

func (r fakeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	children := map[string]schema.Attribute{
		"a": schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf("x", "y")}},
		"l": schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true,
			Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.OneOf("p", "q"))},
		},
		"d": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("AND")},
	}
	enum := []string{"p", "q"}
	if r.extraChild {
		children["e"] = schema.StringAttribute{Optional: true}
		enum = append(enum, "z")
	}
	children["m"] = schema.ListAttribute{
		ElementType: types.StringType,
		Optional:    true,
		Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtMost(3), stringvalidator.OneOf(enum...))},
	}
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"n": schema.SingleNestedAttribute{Optional: true, Attributes: children},
		"r": schema.StringAttribute{
			Required:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:    []validator.String{stringvalidator.LengthAtMost(5)},
		},
	}, Blocks: map[string]schema.Block{
		"b": schema.ListNestedBlock{},
	}}
}

func (fakeResource) Create(context.Context, resource.CreateRequest, *resource.CreateResponse) {}
func (fakeResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse)       {}
func (fakeResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}
func (fakeResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}

func TestBuild_Fake(t *testing.T) {
	ctx := context.Background()
	d, err := Build(ctx, fakeProvider{})
	if err != nil {
		t.Fatal(err)
	}
	s := d.Resources["fake_thing"]
	if got := string(s["n"].Type); got != `"nested:single"` {
		t.Errorf("n.Type = %s", got)
	}
	if got := s["n.a"].Enum; !reflect.DeepEqual(got, []string{"x", "y"}) {
		t.Errorf("n.a.Enum = %v", got)
	}
	if got := s["n.l"].Enum; !reflect.DeepEqual(got, []string{"p", "q"}) {
		t.Errorf("n.l.Enum = %v", got)
	}
	if len(s["n.a"].Validators)+len(s["n.l"].Validators) != 0 {
		t.Errorf("enum validators leaked: %v %v", s["n.a"].Validators, s["n.l"].Validators)
	}
	if s["n.d"].Default == "" {
		t.Error("n.d.Default is empty")
	}
	if !s["r"].RequiresReplace || len(s["r"].Validators) != 1 {
		t.Errorf("r = %+v", s["r"])
	}
	if got := string(s["b"].Type); got != `"block:list"` {
		t.Errorf("b.Type = %s, want a block distinct from a nested attribute", got)
	}
	if len(s["n.m"].Validators) != 1 {
		t.Errorf("n.m.Validators = %v, want the length check kept", s["n.m"].Validators)
	}

	d2, err := Build(ctx, fakeProvider{extraChild: true})
	if err != nil {
		t.Fatal(err)
	}
	s2 := d2.Resources["fake_thing"]
	if !bytes.Equal(s2["n"].Type, s["n"].Type) {
		t.Errorf("adding a child changed n.Type: %s → %s", s["n"].Type, s2["n"].Type)
	}
	if _, ok := s2["n.e"]; !ok {
		t.Error("n.e missing")
	}
	if !reflect.DeepEqual(s2["n.m"].Validators, s["n.m"].Validators) {
		t.Errorf("adding an enum value changed n.m.Validators: %v → %v", s["n.m"].Validators, s2["n.m"].Validators)
	}
}

func realDump(t *testing.T) Dump {
	t.Helper()
	d, err := Build(context.Background(), fianuprovider.New("test")())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestBuild_RealProvider(t *testing.T) {
	d := realDump(t)
	if len(d.Resources) != 15 {
		t.Errorf("resources = %d, want 15", len(d.Resources))
	}
	idx := d.Resources["fianu_index"]
	for _, p := range []string{"path", "detail.asset_type"} {
		if !idx[p].RequiresReplace {
			t.Errorf("fianu_index %s: RequiresReplace = false", p)
		}
	}
	if len(d.Resources["fianu_notification"]["channels"].Enum) == 0 {
		t.Error("fianu_notification channels.Enum is empty")
	}
	if len(d.DataSources) == 0 || len(d.Actions) == 0 || len(d.Provider) == 0 {
		t.Errorf("data sources %d, actions %d, provider attrs %d", len(d.DataSources), len(d.Actions), len(d.Provider))
	}
}

func TestBuild_IsDeterministic(t *testing.T) {
	var a, b bytes.Buffer
	if err := Write(&a, realDump(t)); err != nil {
		t.Fatal(err)
	}
	if err := Write(&b, realDump(t)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two builds wrote different bytes")
	}
}

func TestReadWrite_RoundTrip(t *testing.T) {
	var first bytes.Buffer
	if err := Write(&first, realDump(t)); err != nil {
		t.Fatal(err)
	}
	d, err := Read(bytes.NewReader(first.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	var second bytes.Buffer
	if err := Write(&second, d); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Error("Read then Write changed the bytes")
	}
	if first.Bytes()[first.Len()-1] != '\n' {
		t.Error("no trailing newline")
	}
}
