# Provider-logic register

This register lists every rule that the provider applies and core does not. Core owns entity shape, names, defaults, validation, enums, and CEL handling. The provider keeps a rule only when the rule is about Terraform itself.

Each row has a disposition:

- **Keep**: the rule is Terraform-specific. The provider maintains it permanently.
- **Delete**: the rule belongs to core. The reason column names the task that removes it.
- **Move to core**: the rule belongs to core, but core does not check it yet. The provider keeps it until core does, then deletes it.

## How the register is enforced

`TestValidatorsComeFromCore` in `internal/provider/register_test.go` parses every non-test `.go` file under `internal/`. It fails on these sites unless the line above holds `// provider-logic: <ID>`, and `<ID>` is a row in this file:

- A call into a `terraform-plugin-framework-validators` package, a schema default package, or a schema plan modifier package, such as `stringvalidator.OneOf`, `int64validator.Between`, `booldefault.StaticBool`, or `stringplanmodifier.RequiresReplace`, unless every argument is built only from core values: a core selector, or `string`, `strs`, or `append` over core values. A call with no arguments counts. A call whose arguments are all such calls, such as `listvalidator.ValueStringsAre(...)`, is checked through its inner calls.
- Any other use of such a function, such as storing it in a variable.
- A `OneOf` whose arguments are core constants of one type, when core declares more constants of that type. A marker does not excuse it. The marker must end `omits <Const> ...`, naming exactly the constants the call leaves out, so a constant that core adds later still fails the test. A call that picks a few values of a broad type, such as two of core's entity types, ends its marker `picks` instead.
- A `ValidateConfig`, `ValidateResource`, `ConfigValidators`, `ModifyPlan`, `Validate<Type>`, `PlanModify<Type>`, or `Default<Type>` method.

The test also fails when any `// provider-logic:` marker names an ID that is not a row.

`UseStateForUnknown` is not flagged. It keeps a computed value from one plan to the next and holds no rule.

The test cannot see a default or a check written in plain Go, such as filling in a value in a build function. Mark those sites by hand.

To keep a new rule, add a row here, then add the marker. To use an enum, pass core's typed constants or core's list function to `OneOf`. When the core field is a plain `string`, add no validator. The server validates.

## Register


| ID | Logic | Disposition | Reason or removal |
|---|---|---|---|
| **K1** | Descriptor-to-Terraform schema rules (`internal/entity/schema.go`, added by Plan 2) | Keep | Terraform schema mechanics. |
| **K2** | HCL-to-JSON transcription (`internal/entity/codec.go`, added by Plan 2) | Keep | Terraform value mechanics. `TestParity` proves that it changes no value. |
| **K3** | Envelope: composite ID, identity schema, and import, and a `path` change replaces the resource (`internal/resources/base/identifier.go`, `identity.go`, `envelope.go`) | Keep | Terraform state mechanics. The path is the entity key, so a new path is a new entity. |
| **K4** | `compat.V0`: v0.7.0 resource names and attribute paths (added by Plan 2) | Keep, frozen | Terraform HCL compatibility. A test fails when it grows. |
| **K5** | `fianu_policy` rejects `detail.type = "exception"`, and `fianu_policy_exception` defaults it (`internal/resources/policy/kind.go`, `typeAttribute` in `policy/resource.go`) | Keep | Core has one policy entity. Terraform splits it into two resources. |
| **K6** | `jsontypes.Normalized` on JSON-string attributes (`variations[].policy` in `internal/resources/policy/variations.go`) | Keep | Terraform type check. It replaces the silent `{}` that `parsePolicyDetail` sent for invalid JSON. |
| **K7** | `fianu_control_test` builds a test control from action HCL, with every case `Enabled: true`, and tests only `control` and `gate_control` entities (`internal/actions/control_test/action.go`) | Keep | Terraform action input shape. |
| **K8** | Provider configuration and authentication (`internal/provider/provider.go`) | Keep | Terraform provider mechanics. |
| **K9** | Plan-time warnings for 401, 403, and "reference not found", and the `plan_validation` setting (added by Plan 2) | Keep | Terraform plan mechanics. |
| **K10** | `version.uuid` drift detection in private state (added by Plan 2) | Keep | Terraform drift mechanics. |
| **K11** | `fianu_notification` and `fianu_entity_pod` stay handwritten, and a change to a pod's key fields replaces the resource (`internal/resources/notification`, `internal/resources/entitypod`) | Keep until core describes pod routes | These resources use pod routes, not the deploy route. The key fields are the pod's primary key, so an in-place update would write a second pod and leave the first. |
| **K12** | Terraform Registry ingestion: a release reaches the Registry only through the Registry's repo webhook | Keep, manual | On 2026-12-14 the repo had no webhooks (`GET /repos/fianulabs/terraform-provider-fianu/hooks` returned `[]`), and v0.7.0 never listed, though its assets, signing key `A6D7532CDFC057BB`, and manifest match v0.6.0. When `registry-check` alerts, open the provider in the Registry UI and run **Resync**, which should also recreate the webhook. |
| **K13** | `schema/coverage.json` covers custom-marshalled entities by reflection only: controls, policy, standard, targets, entity template, and attestation block schema | Keep until Plan 2 | Reflection reads struct tags. It can miss a wire key that a custom `MarshalJSON` writes. Plan 2's round-trip test closes the gap. |
| **K14** | A JSON-string attribute must parse before the provider decodes it. The `ValidateConfig` methods of `fianu_tool` (`sources[].schema`), `fianu_platform` (its `jsonencode` attributes and `sources[].schema`), `fianu_form` (`elements[].options`), `fianu_report_template` (`layout_config`), and `fianu_control` (`template.template_content`, `template.schema_snapshot`) | Keep | The provider decodes these strings into core maps before it sends the entity. The server never sees the string, so only the provider can name the attribute that failed. |
| **K15** | A form reference in `fianu_control` takes exactly one of `path` or `uuid`, and neither may be empty (`internal/resources/control/form.go`) | Keep | Terraform reference shape. The wire form reference is built from whichever attribute is set. |
| **K16** | A core enum's empty-string value is written by omitting the attribute, so `OneOf` leaves it out: gate check `completion_action` (`internal/resources/gate/checks.go`) | Keep | Terraform shape. An omitted attribute is null, which the provider sends as the empty value. |
| **K17** | A change to an index's `asset_type` replaces the resource (`internal/resources/index/detail.go`) | Keep | Terraform plan shape. Core updates the index in place, but every member and every policy and gate edge changes, so the plan shows a destroy and a create. |
| **K18** | `fianu_form` sends every form as published and active (`buildEntity` in `internal/resources/form/resource.go`) | Keep | Terraform state mechanics. Core defaults a new form to draft and inactive, and the form read returns only active forms, so a draft form would vanish from state on the next refresh. |
| **M1** | Rules that core does not check yet, all in `internal/movetocore/movetocore.go`: `combine_with` is `AND` or `OR`, an approval rule's `enabled` defaults to `true`, a gate check's `protection_level` defaults to `enforce`, entity `path` and `name` are 1 to 255 characters, `sampling_rate` is between 0 and 1, `domains` is not empty when set, an evaluation case `type`, in `fianu_control` and in the `fianu_control_test` action, is one of 7 of core's `ControlResource` values, a domain `scheme` is `https` or `http`, a health check `http_method` is a standard HTTP method, `output_formats` are `pdf`, `html` or `json`, a source `note` is one of core's `NoteType` values, and a source `integration.type` is `platform` or `tool` | Move to core | Core reads any `combineWith` other than `OR` as `AND`, so a typo changes the rule's meaning. Core's `enabled` zero value is `false`. Core rejects an empty `protectionLevel`. Core checks none of the others, so a typo deploys and fails later at run time. Other clients, such as `fianu console deploy` and the UI, get none of these checks. Add each rule to core, wait until production runs that core, then delete it from the package. `TestValidatorsComeFromCore` fails on an M1 marker outside that package. `TestCoreStillLacksRule` fails when core starts enforcing a rule or defaults it differently, which makes that core sync breaking. |
| **D1** | `combineWith` defaults to `AND`, and expressions get `seq` numbers (`internal/resources/base/criteria.go`, `internal/resources/index/detail.go`) | Delete | Core `Defaults()` does both. Plan 2. |
| **D2** | `criteria_validator.go` runs core `IsValid()` at plan time | Delete | The server dry run through `base.DryRunPlan` replaces it. Plan 2. |
| **D3** | `parsePolicyDetail` turned invalid JSON into `{}` | Delete | Removed by Plan 1 Task 10. K6 rejects invalid JSON at plan time, and `parsePolicyDetail` returns its decode error. |
| **D4** | Hand-typed enum lists in `base/sources.go`, `base/criteria.go`, `base/approvals.go`, `platform/detail.go`, `form`, `instance`, `reporttemplate`, and `notification/enums.go` | Delete | Removed by Plan 1 Task 9. Each site now passes core's typed constants or core's list function. A site whose core field is a plain `string` has no validator. |
| **D5** | `fianu_policy` `ValidateConfig`: every variation needs `criteria.asset.type` | Delete | Removed by Plan 1 Task 10. It restated the server's `PolicyIsValid`, which rejects the deploy with `policy has no asset binding`. The other five `ValidateConfig` methods are K14. |
| **D6** | Deploys sent no deployment mode, so the server applied a partial update | Delete | Removed by Plan 1 Task 10. `base.Deploy` sends `DeploymentModeOverwrite` on every deploy. |
| **D7** | Index `kind` hides `default` (`internal/resources/index/detail.go`) | Delete | The core `enum` tag excludes it. Plan 2. |
| **D8** | Gate path-to-UUID resolution and the second policy entity (`internal/resources/gate/variations.go`, `gate/resource.go`) | Delete | The core gate deployer does both. Plan 2. |
| **D10** | Plan-time copies of checks that core already makes: `form.elements` and `target.environments` not empty, approval `history.max_assets` between 1 and the core maximum, and approval `action.requirements[].count` at least 1 | Delete | Removed by the interrogate fixes on PR #17. Core `Form.Validate`, the target deployer, and `approvals.Validate` reject these at deploy. |
| **D9** | 13 per-entity fetch routes (`internal/datasources/entity/kind.go`) | Delete | Core `FetchEntity` and a descriptor-driven data source replace them. Plan 2. |
