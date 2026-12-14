// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package schemadump

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

func TestWalk_CustomTypeAndObjectValidator(t *testing.T) {
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"body":  schema.StringAttribute{Required: true, CustomType: jsontypes.NormalizedType{}},
		"plain": schema.StringAttribute{Optional: true},
		"items": schema.ListNestedAttribute{Optional: true, NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"a": schema.StringAttribute{Optional: true},
				"b": schema.StringAttribute{Optional: true},
			},
			Validators: []validator.Object{objectvalidator.ExactlyOneOf(path.MatchRelative().AtName("a"), path.MatchRelative().AtName("b"))},
		}},
	}}
	out := Schema{}
	if err := walk(context.Background(), out, "", reflect.ValueOf(s)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out["body"].CustomType, "jsontypes") {
		t.Errorf("body custom type = %q, want a jsontypes type", out["body"].CustomType)
	}
	if out["plain"].CustomType != "" {
		t.Errorf("plain custom type = %q, want empty", out["plain"].CustomType)
	}
	if len(out["items"].Validators) != 1 {
		t.Errorf("items validators = %v, want the object validator", out["items"].Validators)
	}
}

func TestClassify_CustomTypeAdded(t *testing.T) {
	o, n := base(), base()
	r := n.Resources["fianu_x"]["r"]
	r.CustomType = "jsontypes.NormalizedType"
	n.Resources["fianu_x"]["r"] = r
	if got, reasons := Classify(o, n); got != Breaking {
		t.Errorf("class = %s %v, want breaking", got, reasons)
	}
}
