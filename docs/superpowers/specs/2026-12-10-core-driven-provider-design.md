# Core-driven provider design

Status: proposal, revision 2, 2026-12-14. Revision 1 was synthesized from two independent designs and a cross-judge. Revision 2 fixes 17 findings from an adversarial review (`/pstack:interrogate`), each proven by a run. See "How this design was made" at the end.

## Why

On 2026-12-10, an American Airlines `fianu_index` failed with `F_40001 expression compilation failed`. The provider ran canonical CEL through `cel.ParseExpression`, a rewriter that neither the console UI nor `fianu console deploy` calls. v0.7.0 removed that call. The cause was not a stale copy of core code. It was provider code that changed values core's own path sends unchanged.

The provider still holds the same kind of code, and it copies core in other ways:

- `base/criteria.go:159,172` and `index/detail.go` default `combineWith` to `AND` and number expressions with `Seq: i + 1`.
- About 20 `stringvalidator.OneOf` lists hold hand-typed enum values. Some are stricter than core, such as the report template's `pdf`, `html`, and `json`.
- `base/criteria_validator.go:69` runs core's `IsValid()` at the pinned core version during plan, which can disagree with the server.
- `policy/variations.go:90` turns invalid JSON into `{}` without an error.
- `gate/variations.go` resolves control and gate paths to UUIDs during apply, and deploys and archives a second policy entity.
- `datasources/entity/kind.go` holds 13 per-entity fetch routes.
- `fianu_control` sends no deployment mode, so the server applies a partial update, and an attribute removed from HCL stays on the server.
- 15 resources restate core's entity structs by hand. Only `fianu_control` uses a core builder.
- The provider pins core `v2.24.29`. Nothing keeps the pin current, and the pin is not the version production runs.

## Goals

- The provider is a client of core. Core owns entity shape, names, defaults, validation, enums, and CEL handling.
- Every piece of logic the provider keeps is listed in one register, with the reason it is Terraform-specific. A test fails when unlisted logic appears.
- The provider always runs the core version production runs, or one open PR brings it there.
- A core change that the provider does not expose yet keeps the sync PR open and red. It never merges silently.
- A merged sync PR produces a tag, a signed release, and a Terraform Registry listing, and any failure on that path raises an alert.

## Non-goals

- Changing what Terraform users write today. v0.7.0 HCL keeps working.
- Validating entity semantics in the provider. The server is the only validator.

## Anti-goals

- A provider-side override file that grows with every core field.
- A release that breaks customer HCL because core renamed a field.
- A sync that merges while a new core field has no Terraform attribute and no recorded decision.

## Ownership

| Concern | Owner | Location |
|---|---|---|
| Entity fields, JSON keys, nesting, doc text | core | structs in `external/db/types/fianu/entities` |
| Authoring contract per field | core | `spec` struct tag, generated into `external/pkg/entityspec` |
| Defaults, `seq` numbering, `combineWith`, CEL handling, cross-field validity | core server | `Defaults()`, `IsValid()`, `pkg/entities_files` deployers |
| Enum values, including values hidden from authors | core | typed `const` blocks and the `enum` tag |
| Gate policy resolution: control and gate paths to UUIDs, the embedded policy entity | core server | gate deployer |
| Canonical example payloads per entity type | core | `external/pkg/entityspec/testdata/<type>/*.json` |
| Read and archive route per entity type | core | SDK `FetchEntity` and `ArchiveEntity` |
| Terraform mechanics | provider | `internal/entity`, `internal/resources/base`, `internal/provider`, `internal/actions` |
| Logic the provider keeps, and why | provider | `docs/provider-logic.md`, the register |
| Which core keys Terraform exposes or omits, and why | provider | `schema/coverage.json` |
| Core pin, tag, release, Registry check | automation | `.github/workflows` |

### The provider-logic register

`docs/provider-logic.md` lists every rule the provider applies that core does not. Each entry has an ID, the file and line, a reason, and a disposition: **Keep** (Terraform-specific, permanent maintenance) or **Delete** (belongs to core, with the task that removes it). Two tests enforce it:

- `TestValidatorsComeFromCore` walks `internal/` and fails on any `OneOf` argument that is a string literal or a provider-local list, unless the register lists it.
- `TestCoverage` fails when a core JSON key has no entry in `schema/coverage.json`. An `omit` entry needs a reason, so every unexposed core field is a listed decision.

The register starts with this content:

| ID | Logic | Disposition | Reason or removal |
|---|---|---|---|
| K1 | Descriptor-to-Terraform rules (`internal/entity/schema.go`) | Keep | Terraform schema mechanics |
| K2 | HCL-to-JSON transcription (`internal/entity/codec.go`) | Keep | Terraform value mechanics. `TestParity` proves it changes no value. |
| K3 | Envelope: composite ID, identity schema, import | Keep | Terraform state mechanics |
| K4 | `compat.V0`: v0.7.0 resource names and attribute paths | Keep, frozen | Terraform HCL compatibility. A test fails when it grows. |
| K5 | `policy/kind.go`: `fianu_policy` rejects type `exception`, and `fianu_policy_exception` defaults it | Keep | One core entity split into two Terraform resources |
| K6 | `jsontypes.Normalized` on JSON-string attributes | Keep | Terraform type check. It replaces the silent `{}` in `parsePolicyDetail`. |
| K7 | `fianu_control_test` builds a test control from action HCL, every case `Enabled: true` | Keep | Terraform action input shape |
| K8 | Provider config and auth | Keep | Terraform provider mechanics |
| K9 | Plan-time warnings for 401, 403, and "reference not found", and `plan_validation` | Keep | Terraform plan mechanics |
| K10 | `version.uuid` drift in private state | Keep | Terraform drift mechanics |
| K11 | `fianu_notification` and `fianu_entity_pod` stay handwritten | Keep until core describes pod routes | They use pod routes, not the deploy route |
| D1 | `combineWith` default and `seq` numbering (`base/criteria.go`, `index/detail.go`) | Delete | Core `Defaults()`, Plan 2 |
| D2 | `criteria_validator.go`: core `IsValid()` at plan time | Delete | Server dry run through `base.DryRunPlan`, Plan 2 |
| D3 | `parsePolicyDetail`: invalid JSON becomes `{}` | Delete | K6, Plan 1 |
| D4 | Hand-typed enum lists in `base/sources.go`, `base/criteria.go`, `base/approvals.go`, `platform/detail.go`, `form`, `instance`, `policy/variations.go`, `reporttemplate`, `notification/enums.go`, `control_test` | Delete | Core constants where core exports them, otherwise no validator. Plan 1. |
| D5 | Six `ValidateConfig` methods (tool, platform, control, policy, form, report template) | Classify | Each rule becomes K (Terraform attribute shape) or is deleted. Plan 1. |
| D6 | No deployment mode on deploys | Delete | Send `DeploymentModeOverwrite` from one `base` helper. Plan 1. |
| D7 | Index `kind` hides `default` | Delete | Core `enum` tag excludes it, Plan 2 |
| D8 | Gate path-to-UUID resolution and the second policy entity | Delete | Core gate deployer, Plan 2 |
| D9 | 13 per-entity fetch routes in `datasources/entity/kind.go` | Delete | Core `FetchEntity` and a descriptor-driven data source, Plan 2 |

### What changes where

| Core change | Core repo | Provider repo |
|---|---|---|
| Add a field to `IndexDetail` | Add the field, a doc comment, and a `spec` tag. Run `go run ./hack/specgen`. | Engine entity: no hand edit. The sync PR is `minor` and auto-merges. Handwritten entity: `TestCoverage` fails, and the sync PR stays open until someone exposes the field or adds an `omit` entry with a reason. |
| Rename a JSON key | Add the new key. Tag the old key `deprecated=use <new>`. The server accepts both. | `minor`: a new attribute, and the old one shows a deprecation warning. Removing the old key later is `breaking`. |
| Change a semantic, such as CEL normalization | Change the deployer, `Defaults()`, or `IsValid()`. | No change. The PR is `patch`. The live contract test proves every example still deploys and re-plans empty. |
| Add an enum value | Add the `const`. | `minor`. The validator reads core's list. |
| Add an entity type | Tag the structs and add fixtures. | The new resource and data source appear in the sync PR. |
| A new Terraform feature | Nothing | A human-reviewed engine PR, with a register entry. |

## Approaches considered

**A. Core descriptor and one generic provider engine (picked).** Core generates a typed descriptor of every deployable entity from `spec` struct tags and doc comments. The provider builds every resource schema from it at startup and sends the same JSON document that `fianu console deploy` sends. Cost: core does real work, and one engine bug affects every resource.

**B. Generated typed provider code.** Rejected because it needs a provider-side override file for names, computed fields, and replacement, which is per-field upkeep.

**C. One dynamic `spec` attribute**, in the style of `kubernetes_manifest`. Rejected because it breaks every v0.7.0 configuration and loses per-attribute docs, diffs, validation, and replacement.

Also rejected:

- **`swagger.yaml` as the source.** Its entity models describe the read shape, with no input, output, or immutable markers.
- **A schema fetched from the server.** Terraform reads the provider schema before `Configure` runs.
- **Import bans as the guarantee that the engine changes no value.** The review proved both bans are bypassable: the engine reaches typed entities through `base`, and `(*entities.Policy).Prepare()` reaches the CEL rewriter without importing `cel`. Lint rules stay as tripwires. The guarantee is `TestParity` plus the verbatim canaries.
- **Offline `IsValid` in the provider.** It is a second validator at the pinned core version.
- **A breaking `v1.0.0` with HCL migration tooling.** It forces customers to rewrite configs for a change they did not ask for.

## Design

### Core descriptor

`hack/specgen` sits next to `hack/sdkgen`. It reads the Go AST for `spec` tags, doc comments, and typed `const` enum blocks, then writes `external/pkg/entityspec/zz_generated_entities.go`. Core CI fails when that file is stale.

Tag flags:

| Flag | Meaning |
|---|---|
| `input` | The author sets it. |
| `output` | The server sets it. Read back, never sent. |
| `volatile` | An output that changes with server workflow, such as `version.status`. |
| `internal` | A wire key the server owns, such as `seq`. Never exposed, never sent. |
| `required`, `immutable`, `secret` | Required input, replace on change, sensitive. |
| `default=<v>` | The server default for an omitted input. |
| `enum` | Values come from the field type's `const` block. |
| `enumexclude=<a>\|<b>` | Values hidden from authors, such as index kind `default`. |
| `deprecated=<message>` | Deprecation message. |

Every JSON key the struct emits must carry a tag. A key with no tag fails the round-trip test, so a field cannot slip out of the descriptor.

```go
// core: external/pkg/entityspec/spec.go
type Field struct {
	JSON, Doc   string
	Kind        Kind    // String, Int, Float, Bool, Object, List, Map, JSON
	Elem        *Field  // List, Map
	Fields      []Field // Object
	Required, Immutable, Output, Volatile, Internal, Secret bool
	Default     *string
	Enum        []string // after enumexclude
	Deprecated  string
}
type Entity struct {
	Type   variables.EntityType
	Doc    string
	Root   []Field // wire keys outside detail, such as target environments
	Detail []Field
}
func All() []Entity
func Fixtures(t variables.EntityType) [][]byte

// core: external/pkg/sdk/v2. Dispatches to the generated per-entity methods.
func (c *Client) FetchEntity(ctx context.Context, t variables.EntityType, key string) (json.RawMessage, error)
func (c *Client) ArchiveEntity(ctx context.Context, t variables.EntityType, key, uuid string) error
```

Routes differ per entity. Index fetch and archive both use `/api/entities/indexes/:key`. Control archives by UUID under `/api/entities/archive/control/`. Instances use `/api/integrations/`. `FetchEntity` and `ArchiveEntity` call the generated methods, so the routes stay generated.

Core server work this design depends on:

- The generic deploy route accepts `index`. Today `DeployEntityFileRequest.IsValid` rejects it (`pkg/entities_files/handler.go:499`).
- A dry run executes `Resolve`, `Validate`, and the CEL compile, then rolls back, with no events, hooks, or signing. Today `StandardEntityDeployer.DeployFromRawContent` skips them (`standard_deployer.go:207`).
- `Defaults()` numbers `seq` and defaults `combineWith`.
- The gate deployer accepts control and gate paths in a gate's embedded policy, and creates and archives that policy itself.

### Provider engine

```go
// internal/provider/provider.go
func (p *fianuProvider) Resources(context.Context) []func() resource.Resource {
	out := []func() resource.Resource{entitypod.NewResource, notification.NewResource}
	described := map[variables.EntityType]entityspec.Entity{}
	for _, e := range entityspec.All() {
		described[e.Type] = e
	}
	for _, t := range managedTypes { // every entity type v0.7.0 manages, sorted
		if hw, ok := handwritten[t]; ok {
			out = append(out, hw...)
			continue
		}
		out = append(out, entity.NewResource(described[t], compat.V0[t]))
	}
	return out
}
```

`managedTypes` is the fixed list of entity types the provider exposes. A type that is in neither `handwritten` nor the descriptor fails a test, so no resource can drop out.

```go
// internal/entity
func attribute(f entityspec.Field, path string, c compat.Names) schema.Attribute
func encode(root, detail tftypes.Value, e entityspec.Entity) (map[string]any, error)
func decode(wire map[string]any, e entityspec.Entity, mode decodeMode) (root, detail tftypes.Value, err error)
```

| Descriptor | Terraform |
|---|---|
| `input` | `Optional`, or `Required` when `required` is set |
| `output` | `Computed` and `UseStateForUnknown`. Refreshed on Read, never sent. |
| `volatile` | `Computed` without `UseStateForUnknown` |
| `internal` | Not in the schema, never sent |
| `immutable` | `RequiresReplaceIf(prior value is not null)`. Its description contains `destroy and recreate the resource`, so `schemadump` detects it. |
| `default` | `Optional`, `Computed`, and a static `Default` |
| `secret` | `Sensitive`, never hydrated |
| `enum` | `stringvalidator.OneOf` with the descriptor's values |
| `deprecated` | `DeprecationMessage` |
| `Kind JSON` | String with `jsontypes.Normalized` |
| Attribute name | `snake_case(json key)`, unless `compat.V0` names the path |
| Resource name | `fianu_<entity type>`, unless `compat.V0` names it |
| Doc comment | `MarkdownDescription` |

`compat.Names` is keyed by dotted JSON path, not by bare key. Core uses `policy` for both `PolicyDetail.Variations` and `PolicyVariation.Policy`, so `policy` maps to `variations` and `policy.policy` maps to `variations.policy`. Resource names are in the same table: entity type `template` maps to `fianu_report_template`.

**Write.** `encode` emits only the keys the user set, as `{name, path, type, <root fields>, detail}`. `json.Marshal` sorts map keys, so the payload bytes and the idempotency hash change only when the config changes. Every entity deploys through `DeployEntityFile` with `DeploymentModeOverwrite`.

**Plan-time validation.** `base.DryRunPlan` calls `DeployEntityFile` with `dryRun=true` from `ModifyPlan` when every value is known. Handwritten resources and engine resources both use it. A "reference not found" error and a 401 or 403 become warnings. `plan_validation = "off"` turns it off.

**Drift.** Read never reads back input fields. Read refreshes `output` and `volatile` fields. Private state stores the applied `version.uuid`. A different server value marks `version` unknown, so Terraform plans an update.

**Import.** `ImportState` sets `path`. When `detail` is null, the first Read decodes everything once.

**Data sources.** One generic data source per described entity type reads through `FetchEntity` and exposes every field as computed. It replaces `datasources/entity/kind.go`.

**Docs and examples.** `go generate` runs `tfplugindocs`. Descriptions come from core doc comments. `examples/resources/fianu_<type>/resource.tf` is generated from fixtures. The three vendored control showcases stay handwritten.

### What guards the provider against changing values

- `TestParity`: for every core fixture, generate HCL, apply it against the stub, and require the captured `detail` and root fields to equal the fixture. Any value transform fails it.
- The verbatim canaries for every resource that sends CEL: index, policy, policy exception, gate, environment, and notification.
- `forbidigo` tripwires: `cel.ParseExpression` and `(*entities.Policy).Prepare` may not be called anywhere in `internal/`.

### Sync automation

1. **Version source.** `prod-core-version.sh` finds the newest `deploy-prod.yaml` run in `fianulabs/core-deploy` whose `Deploy PROD` jobs all succeeded. It reads `envs/prod/values-image.yaml` at that run's head commit and prints `.console.service.image.tag`. Core image tags equal core git tags. A promotion merged to `main` whose rollout failed is ignored.
2. **Triggers.** `deploy-prod.yaml` gets a `notify-provider` job after a successful deploy, which sends `repository_dispatch` with no payload. `core-sync.yaml` also runs on a daily cron and by hand.
3. **Bump.** `.github/scripts/core-newer.sh` compares the production version with the pin. A pseudo-version or pre-release pin is older than the same plain version. Both jobs run this script, and it never downgrades. Otherwise the job runs `go get` and `go mod tidy`.
4. **Classify.** The class is the highest of three results:
	- `breaking` when `go build` or `go generate` fails.
	- `breaking` when `TestCoverage` fails, which means core has a key with no coverage entry. The PR body lists the keys.
	- The `schemadiff` class.
5. **Push.** Only the bot writes `sync/core` (ruleset `sync-core.json`). A person fixes a breaking sync in a normal reviewed PR to `main`. When `main` already pins production's version, the sync closes the stale `sync/core` PR. `sync-push.sh` also refuses to overwrite commits by anyone but the bot, in case the ruleset is missing.
6. **Merge.** `patch` and `minor` PRs auto-merge after the required checks. `breaking` PRs wait for a human.
7. **Tag.** `tag.yaml` runs after `ci` passes on a push to `main`. It tags the commit that `ci` tested, computes the next version from `schemadiff` since the last tag, and pushes the tag with the App token. A failing test or contract run on `main` stops the release, and the `alert` job in `ci.yaml` opens an issue. `tag.yaml` has no manual trigger, because a manual run would skip the `ci` check. To retry, re-run its run for that commit.
8. **Release.** `pipeline.yaml` releases, and alerts on failure. `registry-check.yaml` runs after every `release` run. It alerts when the run failed, or when the Registry does not list the version.
9. **Watchdog.** `core-sync-watchdog.yaml` runs daily. It alerts when no `core-sync` run succeeded in 48 hours, when the sync PR is older than 48 hours, or when the latest tag has no successful release or no Registry listing.

**Schema dump.** `tools/schemadump` writes `schema/provider.json` from the framework schemas. Each nested attribute records its nesting mode (`single`, `list`, `set`, `map`), not its full object type, so a new child shows as one added attribute. Each attribute records its type, flags, replacement, enum values (also inside list-element validators), default description, and every other validator description.

**Schema diff.** Tightening is `breaking`, and relaxing is `minor`.

| Change | Class |
|---|---|
| Identical | `patch` |
| Resource or attribute added as optional or computed | `minor` |
| Resource or attribute removed | `breaking` |
| Attribute added as required, or optional became required | `breaking` |
| Required became optional | `minor` |
| Leaf type changed, or nesting mode changed | `breaking` |
| Replacement turned on | `breaking` |
| Replacement turned off | `minor` |
| Enum value added, or the enum constraint removed entirely | `minor` |
| Enum value removed while the constraint remains | `breaking` |
| Default added, removed, or changed | `breaking` |
| Another validator added or changed | `breaking` |
| Another validator removed | `minor` |
| Deprecation added | `minor` |

Before 1.0, `breaking` bumps the minor version, and `minor` and `patch` bump the patch version.

**Coverage.** `schema/coverage.json` maps every core JSON key path, per entity type, to `tf:<attribute path>` or `omit:<reason>`. `TestCoverage` reflects over the core structs at the pinned version, starting from a provider table of entity type to Go type, and fails on a missing or stale entry. Envelope keys are checked once, under `_envelope`. Once an entity moves to the engine, its coverage comes from the descriptor and its entries leave the file.

**Required PR checks.**

1. The `ci.yaml` jobs, including `TestCoverage`, `TestValidatorsComeFromCore`, and the `forbidigo` tripwires.
2. `TestParity`, from Plan 2 on.
3. The live contract test against `https://fianu-dev.fianu.io` in a dedicated tenant: apply, an empty second plan, and destroy for every example.

**Auto-merge.** There are four rulesets. The first requires the status checks above on `main`, with no bypass. The second requires a review on `main`, dismisses stale approvals, and requires the approval to come after the last push. The bot App bypasses it in `pull_request` mode only. The third lets only the bot App write `sync/core`. The fourth lets only the bot App create, move, or delete `v*` tags. Auto-merge is pinned to the commit the sync pushed. It applies only to a patch or minor sync whose `go.mod` moves core alone, to the version production runs, and newer than the pin. `publish` reads that version itself and turns auto-merge off before it pushes. The repo setting `allow_auto_merge` must be on.

**Secrets.** Two GitHub Apps keep the merge bypass out of reach of code under review.
- **The read-only App** `fianu-provider-read` (`F_GH_READ_APP_ID`, `F_GH_READ_APP_PRIVATE_KEY`) has `contents: read` and `actions: read` on this repo, `core`, `core-deploy`, and `fior`, and nothing else. It is an org secret in the Actions and Dependabot stores, with visibility "selected". Every job that runs Go uses it: `ci.yaml`, `pipeline.yaml`, the `prepare` job of `core-sync.yaml`, the `version` job of `tag.yaml`, and Dependabot runs. `pipeline.yaml` creates the release with `GITHUB_TOKEN`.
- **The bot App** holds the review bypass and pushes tags and `sync/core`. It is installed on this repo only, and its key exists only as `BOT_APP_ID` and `BOT_PRIVATE_KEY` in the repo environment `automation`, whose deployment branches are `main` only. No org secret holds it. The jobs that use it, `publish` in `core-sync.yaml` and `tag` in `tag.yaml`, run no Go and no module code, because a job can read every secret it references. `publish` applies the patch that `prepare` produced as data and checks it again with scripts copied before the apply. The check rejects other files, file modes, `replace` directives, and NUL bytes. `tag` checks out `main`, not the commit `version` names, and accepts only a commit on `main` and a successor of its last tag. `prepare` and the release build run with no Go cache, so `prepare` cannot write a cache that the release restores.

A PR can edit any workflow, so a secret that PR CI can read must not grant writes. Never set any of these secrets to visibility "all".

**Supply chain.** Every third-party action is pinned to a full commit SHA with a version comment. Dependabot updates the pins.

**Registry ingestion.** v0.7.0 has a complete GitHub release but no Registry listing, while v0.6.0 ingested. Plan 1 finds the cause before it relies on automatic ingestion. If the Registry offers no automatic fix, the manual Resync becomes register entry K12, and the alert names it.

## Migration

The compatibility rule: resource names, attribute names, and state types from v0.7.0 do not change.

- `schema/provider.json` from v0.7.0 is the baseline. Every port must pass `schemadiff` with no `breaking` result.
- `compat.V0` holds v0.7.0 names keyed by JSON path, plus resource names. It never gains a name v0.7.0 did not have, so index `assetType` (a UUID) stays unexposed.
- Target's root fields (`environments`, `aliases`, `documentation`) come from `Entity.Root`.
- An entity whose port still comes out `breaking` stays in `handwritten`, with a register entry. Control `results` is the expected case.
- The first apply of a changed resource after cutover sends different payload bytes, so it creates one new entity version.

## Plans

- Plan 1, `docs/superpowers/plans/2026-12-12-core-sync-pipeline.md`: the sync pipeline, the register, coverage, and the provider-only deletions that need no core change.
- Plan 2, `docs/superpowers/plans/2026-12-12-core-descriptor-engine.md`: the core descriptor and server work, the engine, and the ports.

## Decided

- The sync targets the core version of the last successful production rollout (decision option 1). The provider never gets ahead of production.

## Open

- `examples/resources/fianu_control/unit_tests_pytest/input/occ_case_1.json` looks like a captured run payload, with logs, local paths, and SCM identifiers, in a public repo. The owner must confirm it is synthetic, or replace it and purge it from history.
- Whether the Registry can ingest automatically, which Plan 1 Task 13 answers.

## How this design was made

Revision 1: two designers (Fable xhigh, Opus xhigh) worked from the same traced facts, and a Fable judge scored them. The judge and the synthesizer picked candidate 1 as the base and grafted the mechanics table, fixtures, watchdog, preflight, and `version.uuid` drift from candidate 2.

Revision 2: two adversaries (Fable xhigh, Opus xhigh) tried to break revision 1 and its plans. Each of 17 findings was rerun and reproduced. The main changes:

- The register and `TestValidatorsComeFromCore` make provider-only logic explicit.
- `schema/coverage.json` makes unexposed core fields a recorded decision, not a silent merge.
- The schema dump no longer flags every nested addition as breaking, and it now sees list enums, defaults, and validators.
- The version source is the last successful rollout, not `main`.
- The bot no longer overwrites human fixes.
- Release failures alert.
- Dependabot gets secrets.
- The index deploy route, gate policy resolution, routes, round-trip tagging, path-keyed compat, root fields, and the registration loop are fixed.
- Import bans are demoted to tripwires.
