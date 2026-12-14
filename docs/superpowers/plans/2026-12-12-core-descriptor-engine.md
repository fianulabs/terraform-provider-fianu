# Core descriptor and generic engine: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Core describes every deployable entity, and one provider engine turns that description into Terraform resources and data sources. A core field change reaches Terraform through the sync PR with no provider commit. The register's Delete entries D1, D2, D7, D8, and D9 are gone.

**Architecture:**
- Core `hack/specgen` writes `external/pkg/entityspec` from `spec` struct tags, doc comments, and enum `const` blocks.
- Core takes over four server jobs: index deploys on the generic route, dry runs that validate, `seq` and `combineWith` defaults, and gate policy resolution.
- The provider package `internal/entity` builds schemas from the descriptor, sends only the keys the user set, and reads back only output fields.
- Entities move to the engine one at a time. Each move passes `schemadiff` with no `breaking` result and passes `TestParity`.

**Tech Stack:** Go 1.26, `go/ast`, terraform-plugin-framework v1.19.0, `jsontypes`, `hclwrite`.

**Spec:** `docs/superpowers/specs/2026-12-10-core-driven-provider-design.md` (revision 2). Plan 1 must be done first.

## Global constraints

- Everything in Plan 1's global constraints.
- Core work happens in `/Users/noahkreiger/Documents/fianulabs/core/core`.
- The provider receives core changes only through Plan 1's sync, which follows production. A provider task that needs a core change waits until production runs it. Before that, a local branch may use a `replace` directive, which is removed before the Gate.
- Every JSON key a core struct emits carries a `spec` tag. `internal` covers server-owned keys such as `seq`.
- `compat.V0` holds only v0.7.0 resource names and attribute paths, keyed by dotted JSON path. `TestV0_Frozen` fails when it grows, except in a port task that adds that entity's v0.7.0 names.
- Every new provider rule gets a register entry and a `provider-logic:` marker.
- Doc comments on tagged core fields become public Registry text.

## Review focus

1. An optional attribute is removed from HCL. The server drops it, because every deploy sends `DeploymentModeOverwrite`. Task 18 checks this live.
2. The server rewrites a value on save. The next plan is empty, because Read never reads back inputs. Task 16 checks this live.
3. A plan runs with a read-only token. The dry run returns 403, and the plan warns. Task 17 tests this.
4. An index references a policy that the same apply creates. "Reference not found" warns. Task 17 tests this.
5. A port registers fewer resources than v0.7.0. `TestManagedTypesRegistered` fails. Task 14 tests this.

---

## Part A: core

### Task 1: `entityspec` and `specgen` for index

**Files:**
- Create: `external/pkg/entityspec/spec.go`
- Create: `hack/specgen/main.go`, `hack/specgen/parse.go`, `hack/specgen/parse_test.go`, `hack/specgen/testdata/sample.go`
- Create: `external/pkg/entityspec/zz_generated_entities.go` (generated)
- Modify: `external/db/types/fianu/entities/indexes.go`

**Interfaces:**
- Produces:
	- `Field`, `Entity` (with `Root` and `Detail`), `All()`, and `Fixtures()`, as in the spec.
	- The flag set from the spec's tag table.
	- `go run ./hack/specgen` writes the generated file. `-check` exits 1 when it is stale.

- [ ] **Step 1: Write the failing test.** `TestParse_Sample` covers these cases:
	- Each flag.
	- A doc comment, without the field name prefix.
	- An untagged field that emits a JSON key, which is an error naming the field.
	- `json:"-"`, which is skipped.
	- A nested list of objects.
	- `default=AND`.
	- An unknown flag, which is an error.
	- A field tagged `root`, which goes into `Entity.Root`.
- [ ] **Step 2: Implement** in the `hack/sdkgen` style. The output is sorted and `gofmt`-formatted. `json.RawMessage` and `map[string]any` become `Kind: JSON`.
- [ ] **Step 3: Tag the index structs.**
	- `assetTypePath`: `input,required,immutable`.
	- `description` and `dependentAssetTypes`: `input`.
	- `expressions`: `input,required`.
	- `source`: `input,required`.
	- `seq`: `internal`.
	- `assetType`: `internal`. It is a server-resolved UUID that v0.7.0 never exposed.
- [ ] **Step 4: Run** `go test ./hack/specgen -run TestParse_Sample`. Expected: PASS. `All()` lists `index`.

### Task 2: Staleness check in core CI

- [ ] **Step 1:** Add `go run ./hack/specgen -check` next to the `sdkgen` check in core CI.
- [ ] **Step 2: Verify.** A tagged field added without regenerating makes the check exit 1.

### Task 3: Enum extraction with exclusions (D7)

- [ ] **Step 1: Write the failing test.** `TestParse_Enum`:
	- `Kind IndexKind` tagged `input,enum,enumexclude=default` gives `["write", "write-ahead"]`. The const block holds `write`, `write-ahead`, and `default`.
	- `CombineWith`, tagged `input,enum,default=AND`, gives `["AND", "OR"]` and default `AND`.
	- An excluded value that the const block lacks is an error.
- [ ] **Step 2: Implement.** Run the test. Expected: PASS.

### Task 4: Index fixtures and the round-trip test

- [ ] **Step 1: Add the fixtures.** Add `testdata/index/minimal.json` and `testdata/index/incident_exists.json`. The second holds `$application.properties.application_exposure.(list_string).exists(v, v in ['Internet-Facing'])`.
- [ ] **Step 2: Write `TestRoundTrip`.** For each entity and each fixture:
	1. Unmarshal into the real struct.
	2. Marshal again.
	3. Check that every emitted key, at every depth and including root keys, has a descriptor field. `internal` counts.
	4. Check that every `input` string leaf equals the fixture.
- [ ] **Step 3: Run** `go test ./external/pkg/entityspec -run TestRoundTrip`. Expected: PASS. `seq` passes as `internal`.

### Task 5: The generic deploy route accepts index

**Files:**
- Modify: `pkg/entities_files/handler.go` (the `SupportedDeployEntityTypes` check near line 499), and the deployer dispatch

- [ ] **Step 1: Write the failing test.** `TestDeployEntityFile_Index`: a multipart deploy of `testdata/index/minimal.json` through the handler returns `action: created`. Today it returns `unsupported entity type: index`.
- [ ] **Step 2: Implement.** Add `index` to the supported types, and route it to the index deployer that `server/console/routes.go` registers. Run the test. Expected: PASS.

### Task 6: A dry run validates and writes nothing

**Files:**
- Modify: `pkg/entities_files/standard_deployer.go` (near lines 207, 263, 266, and 277)

- [ ] **Step 1: Write the failing test.** `TestDeployFromRawContent_DryRunCompilesCEL`: a dry run of source `$asset.scm.repository.(string).startsWith(` returns `F_40001`. Afterwards the test checks three things:
	- No row exists for the path.
	- No post-insert hook ran.
	- No `SignGeneric` call happened.
- [ ] **Step 2: Implement.** On a dry run, run `Resolve`, `Validate`, and the compile inside a transaction that always rolls back. Skip the post-insert hooks, signing, and events. `execute` commits through `store.Run`, so pass it a transaction-scoped connection.
- [ ] **Step 3: Run** the new test and the existing non-dry-run index deployer test. Expected: PASS.

### Task 7: `seq` and `combineWith` defaults (D1, core side)

- [ ] **Step 1: Write the test.** `TestIndexDefaults_SeqAndCombine`: two expressions with no `seq` get `seq` 1 and 2, and a missing `combineWith` becomes `AND`. A caller's `seq` is kept. Do the same for policy asset-group expressions.
- [ ] **Step 2: Implement** in `Defaults()`. Run the test. Expected: PASS.

### Task 8: `FetchEntity` and `ArchiveEntity` over the generated methods (D9, core side)

**Interfaces:**
- Produces:
	- `FetchEntity(ctx, t, key) (json.RawMessage, error)`.
	- `ArchiveEntity(ctx, t, key, uuid string) error`.
	- Each is a `switch` on the entity type that calls the generated SDK method. An unknown type returns an error that names it.

- [ ] **Step 1: Write the failing test** against an `httptest` server. Cases:
	- `FetchEntity(index, "a.b")` hits `GET /api/entities/indexes/a.b`.
	- `ArchiveEntity(index, "a.b", "u1")` hits `DELETE /api/entities/indexes/a.b`.
	- `ArchiveEntity(control, "c", "u1")` hits `DELETE /api/entities/archive/control/u1`.
	- `FetchEntity(instance, "i")` hits the `/api/integrations/instances/` route.
	- An unknown type returns an error.
- [ ] **Step 2: Implement** one case per entity type the provider manages. Run the test. Expected: PASS.

### Task 9: The gate deployer owns its embedded policy (D8, core side)

- [ ] **Step 1: Write the failing test.** `TestGateDeploy_ResolvesPolicyPaths`: a gate deploy whose embedded policy names controls and gates by path does three things:
	- It resolves them to UUIDs.
	- It creates the policy entity.
	- It archives that policy when the gate is archived.

	An unknown path is a 400 that names the path.
- [ ] **Step 2: Implement** in the gate deployer. Run the test. Expected: PASS.

- [ ] **Gate E:** The user merges Tasks 1 to 9 in core. A core tag follows, then a production promotion, then Plan 1's sync PR, which carries the new core into the provider.

## Part B: provider engine

### Task 10: `attribute()`

**Files:**
- Create: `internal/entity/schema.go`, `internal/entity/schema_test.go`

**Interfaces:**
- Produces: `func attribute(f entityspec.Field, path string, c compat.Names) (schema.Attribute, bool)`. It returns `false` for an `internal` field.

- [ ] **Step 1: Write the failing tests.**
	- `TestAttribute`: one row per line of the spec's mechanics table. `internal` returns `false`.
	- `TestImmutable_NullPrior`: a null prior does not replace, and a changed value does. The description contains `destroy and recreate the resource`.
	- `TestName`: `assetTypePath` gives `asset_type_path`. With `compat` entry `"assetTypePath": "asset_type"`, it gives `asset_type`. With entries `"policy": "variations"` and `"policy.policy": "variations.policy"`, the inner key stays `policy`.
- [ ] **Step 2: Implement.** Run the tests. Expected: PASS.

### Task 11: `encode` and `decode`

**Files:**
- Create: `internal/entity/codec.go`, `internal/entity/codec_test.go`

**Interfaces:**
- Produces: `encode(root, detail tftypes.Value, e entityspec.Entity) (map[string]any, error)` and `decode(wire map[string]any, e entityspec.Entity, mode decodeMode) (root, detail tftypes.Value, err error)`.

- [ ] **Step 1: Write the failing tests.**
	- `TestEncode_OmitsUnset`.
	- `TestEncode_SkipsOutputsAndInternal`.
	- `TestEncode_RootFields`: target's `environments` is emitted beside `detail`.
	- `TestEncode_StringsVerbatim`: a property test over CEL with quotes, `$`, and unicode.
	- `TestDecode_OutputsOnly`.
	- `TestRoundTrip_Full` over every fixture.
- [ ] **Step 2: Implement.** Run the tests. Expected: PASS.

### Task 12: Engine CRUD

**Files:**
- Create: `internal/entity/resource.go`, `internal/entity/resource_test.go`, `internal/entity/stub_test.go`

**Interfaces:**
- Consumes: `base.Deploy` (Plan 1 Task 10), `FetchEntity`, `ArchiveEntity`, and the envelope helpers.
- Produces: `func NewResource(e entityspec.Entity, c compat.Names) func() resource.Resource`.

- [ ] **Step 1: Build the stub.** It is one generic `httptest` server that records the raw payload bytes and `deploymentMode`.
- [ ] **Step 2: Write the tests.**
	- `TestEngine_SendsOverwrite`.
	- `TestEngine_RemovedAttributeIsDropped`.
	- `TestEngine_SortedKeys`.
	- `TestEngine_Destroy`: it passes both key and UUID to `ArchiveEntity`.
- [ ] **Step 3: Implement.** Run `GOWORK=off TF_ACC=1 go test ./internal/entity -run TestEngine -v`. Expected: PASS.

### Task 13: `compat.V0`

**Files:**
- Create: `internal/compat/v0.go`, `internal/compat/v0_test.go`

**Interfaces:**
- Produces:
	```go
	type Names struct {
		Resource string            // "" means fianu_<entity type>
		Paths    map[string]string // dotted JSON path → dotted HCL path
		Values   map[string][]string // HCL path → allowed values, only for register K5
	}
	var V0 map[variables.EntityType]Names
	```
- [ ] **Step 1: Write the tests.**
	- `TestV0_Frozen`: it counts entries and fails above the committed count.
	- `TestV0_OnlyV07Names`: every HCL path and resource name in `V0` exists in v0.7.0's `schema/provider.json`. That file is read with `git show v0.7.0:schema/provider.json`, or from the Plan 1 baseline copy when the tag predates the file.
- [ ] **Step 2: Add the index entry.** `Paths: {"assetTypePath": "asset_type"}`. There is no `asset_type_uuid` entry.

### Task 14: Wire the provider and port `fianu_index`

**Files:**
- Modify: `internal/provider/provider.go`
- Delete: `internal/resources/index/`
- Modify: `schema/coverage.json` (index entries removed), and `internal/coverage/types.go`

- [ ] **Step 1: Write `TestManagedTypesRegistered`.**
	- `Resources()` returns exactly the 15 v0.7.0 resource names.
	- Every type in `managedTypes` is in `handwritten` or in `entityspec.All()`.
- [ ] **Step 2: Implement the registration loop** from the spec. `handwritten` holds every type except index.
- [ ] **Step 3: Move the index tests.** Move `TestAccFianuIndex_*` to the engine stub. Drop index from coverage, because the descriptor covers it now.
- [ ] **Step 4: Run** `-run 'TestManagedTypesRegistered|TestAccFianuIndex'` in the two packages. Expected: PASS.
- [ ] **Step 5: Classify.** Run `go generate ./...` and `schemadiff` against v0.7.0. Expected: `patch` or `minor`.

### Task 15: Remove D1 from the provider

- [ ] **Step 1: Delete the provider defaults.** Delete `Seq: i + 1` and the `combineWith` default from `base/criteria.go` and the index path. Update the verbatim tests: an unset `combine_with` sends no key, and `seq` is never sent.
- [ ] **Step 2: Run** `-run 'Verbatim|ExprSource|CriteriaPopulates'` in policy, gate, environment, and notification. Expected: PASS. Remove D1 from the register.

### Task 16: Live test for the engine-backed index

- [ ] **Step 1: Run `TestLive_Index`** (Plan 1 Task 18) with credentials. Expected: PASS, including the empty second plan.

### Task 17: `base.DryRunPlan` for every resource (D2)

**Files:**
- Create: `internal/resources/base/dryrun.go`
- Modify: every resource's `ModifyPlan`, and `internal/provider/provider.go` (`plan_validation`)
- Delete: `internal/resources/base/criteria_validator.go`

**Interfaces:**
- Produces: `func DryRunPlan(ctx context.Context, c *fianu.Client, entity any, resp *resource.ModifyPlanResponse)`. It adds a warning for 401, 403, and "reference not found", and an error for any other failure.

- [ ] **Step 1: Write the tests.**
	- `TestPlan_DryRunError`.
	- `TestPlan_403Warns`.
	- `TestPlan_RefNotFoundWarns`.
	- `TestPlan_Off`.
	- `TestPlan_UnknownSkips`.

	Run them for the engine and for one handwritten resource (policy).
- [ ] **Step 2: Implement.** Delete `criteria_validator.go` and D2 from the register.
- [ ] **Step 3: Move the live bad-CEL step** to `PlanOnly: true`.

### Task 18: Import and drift

- [ ] **Step 1: Write `TestImport_EmptyPlan`.**
- [ ] **Step 2: Write `TestDrift_VersionUUID`** with private-state key `applied_version_uuid`.
- [ ] **Step 3: Check the live read.** Confirm against fianu-dev which reads return `version.uuid`. Skip drift for a type that does not return it, and add a register entry for that type.
- [ ] **Step 4: Run** the tests. Expected: PASS.

### Task 19: Wire parity and generated examples

- [ ] **Step 1: Write `TestParity`.** For every engine entity and fixture: generate HCL with `hclwrite`, apply it against the stub, and require the root keys and `detail` to equal the fixture. Check it by injecting an uppercase transform in `encode`. Expected: FAIL. Revert the transform.
- [ ] **Step 2: Add `tools/examplegen`** before `tfplugindocs`. A second `go generate` leaves no diff.
- [ ] **Step 3: Widen the sync path guard** to allow `examples/resources/fianu_[a-z_]*/resource.tf`.

### Task 20: Data sources from the descriptor (D9)

- [ ] **Step 1: Write `TestDataSource_Index`.** `data "fianu_index"` reads through `FetchEntity` and exposes every non-internal field as computed. The v0.7.0 data source names are kept with `compat.V0`.
- [ ] **Step 2: Implement** `entity.NewDataSource`. Each type served by the engine leaves `datasources/entity/kind.go`. Delete the file once that list is empty, and remove D9 from the register.

## Part C: per-entity ports

Port the entities in this order:

1. environment
2. target, which uses `Entity.Root`
3. collection
4. tool
5. platform
6. instance
7. form
8. report template, which has `Resource: "fianu_report_template"` in `compat.V0`
9. policy with policy exception, using path-keyed `compat` and K5 as `Names.Values`
10. gate, after core Task 9 is in production (D8)
11. control

### Tasks 21.a to 31.a: core tags the entity

- [ ] **Step 1: Tag the structs.** Tag every emitted key. Copy each provider description into the field's doc comment where the comment is missing or thinner.
- [ ] **Step 2: Add fixtures.** Add a minimal and a full fixture, based on the provider's `TestAcc<Entity>_FullSpec` payload.
- [ ] **Step 3: Check.** Run `specgen -check` and `TestRoundTrip`. Expected: PASS. Where a custom `MarshalJSON` changes the wire shape, tag the wire-shaped struct the marshaller emits.

### Tasks 21.b to 31.b: the provider ports the entity

- [ ] **Step 1: Add the names.** Add the entity's v0.7.0 resource name and paths to `compat.V0`, and update the frozen count.
- [ ] **Step 2: Move it to the engine.** Remove it from `handwritten`, move its tests to the engine stub, delete its package, and drop its `schema/coverage.json` entries.
- [ ] **Step 3: Check.** Run `-run 'TestManagedTypesRegistered|TestAcc<Entity>|TestParity'`. Run `schemadiff` against v0.7.0. Expected: no `breaking`.
- [ ] **Step 4: Handle a breaking port.** On `breaking`, keep the entity handwritten with a register entry that names the attribute and the reason. Control `results` is the expected case.
- [ ] **Step 5: Run `TestLive`** for the entity: apply, an empty plan, and destroy.
- [ ] **Step 6: For gate only.** Delete `gate/variations.go`'s path resolution and second-policy deploy and archive, and remove D8 from the register.

## Part D: cleanup

### Task 32: Close the register's Delete entries

- [ ] **Step 1: Confirm each Delete entry is gone.** Check D1, D2, D7, D8, and D9 against the register.
- [ ] **Step 2: Check what remains.** Every remaining entry is a Keep. `TestValidatorsComeFromCore`, `TestCoverage`, and `TestManagedTypesRegistered` pass.

### Task 33: Rewrite the provider `CLAUDE.md`

- [ ] **Step 1: Rewrite.** Read pstack `technical-writing` first. Replace "When adding a new entity" with: tag the core structs, add fixtures, and run `specgen`; the provider needs nothing. Describe:
	- `internal/entity`
	- `compat.V0`
	- the sync pipeline
	- `schema/coverage.json`
	- the register, with a link to it
- [ ] **Step 2: Check the paths.** Every path in the new file exists. Check each with `test -e`.

## Done when

- `internal/resources/` holds only notification, entity pod, and the ports that `schemadiff` rejected, each with a register entry.
- A new tagged field on a core detail struct reaches the Registry through the sync PR with no provider commit.
- The register lists only Keep entries.
