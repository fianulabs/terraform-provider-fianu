// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Package movetocore holds every rule the provider enforces only because core
// does not yet: register row M1 in docs/provider-logic.md. Other clients, such
// as `fianu console deploy` and the UI, get none of these checks. Move each
// rule to core, wait until production runs that core, then delete it here.
// TestValidatorsComeFromCore fails on an M1 marker outside this package.
package movetocore

import (
	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"
	db_vars "github.com/fianulabs/core/v2/external/db/variables"
	pkgvariables "github.com/fianulabs/core/v2/external/pkg/variables"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// CombineWith: core reads any combineWith other than OR as AND, so a typo
// silently changes the rule.
func CombineWith() validator.String {
	// No M1 marker: it lists every constant, so TestValidatorsComeFromCore
	// still fails when core adds one.
	return stringvalidator.OneOf(string(fianu_entities.IndexCombineAnd), string(fianu_entities.IndexCombineOr))
}

// ApprovalEnabled: core's zero value for an approval rule's enabled is false,
// so a rule written without it would be off.
func ApprovalEnabled() defaults.Bool {
	// provider-logic: M1
	return booldefault.StaticBool(true)
}

// ProtectionLevel: core rejects an empty gate check protectionLevel and has
// no default.
func ProtectionLevel(v string) string {
	// provider-logic: M1
	if v == "" {
		return string(fianu_entities.ProtectionLevelEnforce)
	}
	return v
}

// PathLength: core does not check the length of an entity path.
func PathLength() validator.String {
	// provider-logic: M1
	return stringvalidator.LengthBetween(1, 255)
}

// NameLength: core does not check the length of an entity name.
func NameLength() validator.String {
	// provider-logic: M1
	return stringvalidator.LengthBetween(1, 255)
}

// SamplingRate: core does not check that a platform sampling rate is a
// fraction.
func SamplingRate() []validator.Float64 {
	return []validator.Float64{
		// provider-logic: M1
		float64validator.AtLeast(0),
		// provider-logic: M1
		float64validator.AtMost(1),
	}
}

// Domains: core accepts an instance with an empty domains list.
func Domains() validator.List {
	// provider-logic: M1
	return listvalidator.SizeAtLeast(1)
}

// EvaluationCaseType: core accepts any ControlResource value, but only these 7
// are evaluation cases. The fianu_control_test action uses it too.
func EvaluationCaseType() validator.String {
	// provider-logic: M1 omits CRDetailTest CRDisplayTest CROccCasePrefix CRPolicy CRPolicyCasePrefix
	return stringvalidator.OneOf(
		string(pkgvariables.CRRule),
		string(pkgvariables.CRRuleTest),
		string(pkgvariables.CRDetail),
		string(pkgvariables.CRDisplay),
		string(pkgvariables.CRReport),
		string(pkgvariables.CRInput),
		string(pkgvariables.CRData),
	)
}

// Scheme: core's InstanceDomain.IsValid only rejects an empty scheme.
func Scheme() validator.String {
	// provider-logic: M1
	return stringvalidator.OneOf("https", "http")
}

// HTTPMethod: core's PlatformHealthCheck.HTTPMethod is a plain string.
func HTTPMethod() validator.String {
	// provider-logic: M1
	return stringvalidator.OneOf("GET", "HEAD", "POST", "PUT", "PATCH", "DELETE")
}

// OutputFormats: core's ReportTemplate.OutputFormats is a plain []string.
func OutputFormats() validator.List {
	// provider-logic: M1
	return listvalidator.ValueStringsAre(stringvalidator.OneOf("pdf", "html", "json"))
}

// Note: core declares the NoteType constants but does not check a source's
// note against them. When this list changes, change the `note` description in
// base/sources.go too.
func Note() validator.String {
	// No M1 marker, for the reason given on CombineWith.
	return stringvalidator.OneOf(
		string(db_vars.NoteTypesAttestation), string(db_vars.NoteTypesOrigin),
		string(db_vars.NoteTypesOccurrence), string(db_vars.NoteTypesTransaction),
		string(db_vars.NoteTypesAssociation),
	)
}

// IntegrationType: core does not check a source integration's type.
func IntegrationType() validator.String {
	// provider-logic: M1 picks
	return stringvalidator.OneOf(string(db_vars.EntityTypePlatform), string(db_vars.EntityTypeTool))
}
