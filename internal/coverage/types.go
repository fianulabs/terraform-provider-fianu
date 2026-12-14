// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package coverage

import (
	"github.com/fianulabs/core/v2/external/db/pods"
	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"
	entity_pods "github.com/fianulabs/core/v2/external/db/types/fianu/entities/pods"
)

// Types maps each Terraform resource to the core struct it deploys. Provider-owned until Plan 2.
var Types = map[string]any{
	"fianu_collection":       fianu_entities.Collection{},
	"fianu_control":          fianu_entities.Control{},
	"fianu_entity_pod":       pods.Pod{},
	"fianu_environment":      fianu_entities.Environment{},
	"fianu_form":             fianu_entities.Form{},
	"fianu_gate":             fianu_entities.Control{},
	"fianu_index":            fianu_entities.Index{},
	"fianu_instance":         fianu_entities.Instance{},
	"fianu_notification":     entity_pods.NotificationConfig{},
	"fianu_platform":         fianu_entities.Platform{},
	"fianu_policy":           fianu_entities.Policy{},
	"fianu_policy_exception": fianu_entities.Policy{},
	"fianu_report_template":  fianu_entities.ReportTemplate{},
	"fianu_target":           fianu_entities.TargetWithEnvironment{},
	"fianu_tool":             fianu_entities.Tool{},
}
