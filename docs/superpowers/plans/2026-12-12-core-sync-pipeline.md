# Core sync pipeline and provider-logic register: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The provider runs the core version that production runs, or one open PR gets it there. A merged PR releases itself to the Terraform Registry. Every rule the provider keeps is listed in one register, and a new core field can never merge silently.

**Architecture:**
- A sync workflow finds the core version of the last successful production rollout and runs `go get` on it.
- It classifies the change three ways: build, coverage of core keys, and the schema diff. It keeps one `sync/core` PR open.
- A merge to `main` tags and releases. A Registry check and a watchdog alert on any failure.
- The register `docs/provider-logic.md` and two tests make provider-only logic explicit.
- This plan deletes the provider-only rules that need no core change.

**Tech Stack:** Go 1.26, terraform-plugin-framework v1.19.0, `golang.org/x/mod/semver`, GitHub Actions, `gh`, `yq`, `jq`, golangci-lint v2 (`forbidigo`).

**Spec:** `docs/superpowers/specs/2026-12-10-core-driven-provider-design.md` (revision 2). Plan 2 (`2026-12-12-core-descriptor-engine.md`) builds on this plan.

## Global constraints

- Run every Go command with `GOWORK=off`. Never run `go test ./...`. Run one package with a tight `-run`.
- Leave changes uncommitted. The user commits. A step that needs a workflow on `main` is a **Gate**: stop and ask the user to merge.
- Run `gofmt -l .` and `~/go/bin/golangci-lint run` before a Gate.
- The production core version is read at run time. Never hard-code it.
- PR CI, `pipeline.yaml`, and Dependabot use the read-only App (`F_GH_READ_APP_ID`, `F_GH_READ_APP_PRIVATE_KEY`). The bypass-capable dev-bot key exists only as `BOT_APP_ID` and `BOT_PRIVATE_KEY` in environment `automation` (main only), used by `tag.yaml` and `core-sync.yaml`. Never visibility "all".
- The provider repo is public. A PR body or issue names the core version, the schema class, and core JSON key names only. It never quotes core commit messages or code.
- Live tests run against `https://fianu-dev.fianu.io` only.
- Shell tests copy the pattern in core `hack/ghalert/alert_test.sh`: a stub `gh` on `PATH` that logs its arguments.
- Every hand-typed `OneOf` argument and every `ValidateConfig` method carries a `// provider-logic: <ID>` comment, and the ID exists in `docs/provider-logic.md`.

## Review focus

1. A promotion is merged to core-deploy `main`, but its rollout fails. The sync must keep the last rolled-out version. Task 11 tests this.
2. A human pushed a fix to `sync/core`. The next bot run must not erase it. Task 11 tests this.
3. Core adds a key that the provider does not expose. The sync PR must be `breaking` and list the key. Tasks 6 and 11 test this.
4. The pin is a pseudo-version of the production tag. The sync must upgrade, not skip. Task 3 tests this.
5. A `release` run fails after a tag. An alert must open. Tasks 4 and 5 test this.

---

### Task 1: Schema dump

**Files:**
- Create: `internal/schemadump/dump.go`, `internal/schemadump/dump_test.go`
- Create: `tools/schemadump/main.go`
- Create: `schema/provider.json` (generated)
- Modify: `generate.go`, `.github/workflows/ci.yaml` (docs job)

**Interfaces:**
- Produces:
	```go
	package schemadump
	type Attr struct {
		Type            json.RawMessage `json:"type"` // leaf: tftypes JSON, e.g. "string"; nested: "nested:single|list|set|map"
		Required        bool            `json:"required,omitempty"`
		Optional        bool            `json:"optional,omitempty"`
		Computed        bool            `json:"computed,omitempty"`
		Sensitive       bool            `json:"sensitive,omitempty"`
		Deprecated      bool            `json:"deprecated,omitempty"`
		RequiresReplace bool            `json:"requires_replace,omitempty"`
		Enum            []string        `json:"enum,omitempty"`
		Default         string          `json:"default,omitempty"`    // the default's Description(ctx)
		Validators      []string        `json:"validators,omitempty"` // sorted descriptions, enum validators excluded
	}
	type Schema map[string]Attr // dotted attribute path → Attr
	type Dump struct {
		Provider    Schema            `json:"provider"`
		Resources   map[string]Schema `json:"resources"`
		DataSources map[string]Schema `json:"data_sources"`
		Actions     map[string]Schema `json:"actions"`
	}
	func Build(ctx context.Context, p provider.Provider) (Dump, error)
	func Write(w io.Writer, d Dump) error // json.MarshalIndent, two spaces, trailing newline
	func Read(r io.Reader) (Dump, error)
	```
	`go run ./tools/schemadump -o schema/provider.json` writes the dump.

- [ ] **Step 1: Write the failing tests.** `TestBuild_Fake` uses a fake provider with one resource. The resource has these attributes:
	- `n`: a `SingleNestedAttribute` holding `a` (a string with `OneOf("x","y")`), `l` (a list of strings with `listvalidator.ValueStringsAre(stringvalidator.OneOf("p","q"))`), and `d` (Optional, Computed, with default `stringdefault.StaticString("AND")`).
	- `r`: a string with `RequiresReplace`, and a `LengthAtMost(5)` validator.

	Assert these results:
	- `n.Type` is `"nested:single"`.
	- `n.a.Enum` is `["x","y"]`, and `n.l.Enum` is `["p","q"]`.
	- `n.d.Default` is not empty.
	- `r.RequiresReplace` is true, and `r.Validators` holds one entry.
	- Adding a child to `n` leaves `n.Type` unchanged.

	Also write these tests:
	- `TestBuild_RealProvider`: 15 resources, `fianu_index` has `path` and `detail.asset_type` with `RequiresReplace`, and `fianu_notification` has non-empty `channels.Enum`.
	- `TestBuild_IsDeterministic` and `TestReadWrite_RoundTrip`.
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/schemadump -run 'TestBuild|TestReadWrite' -v`. Expected: FAIL, package missing.
- [ ] **Step 3: Implement `Build`.** Get each schema from the framework. Walk attributes with reflection over fields `Attributes`, `NestedObject.Attributes`, `Blocks`, `PlanModifiers`, `Validators`, and `Default`, so one walker serves the resource, data source, action, and provider schemas.
	- A nested attribute records only its nesting mode. Its children record themselves.
	- `RequiresReplace` is set when a plan modifier's description contains `destroy and recreate the resource`.
	- `Enum` comes from any validator whose description contains `value must be one of: `. Parse the quoted values after it. This also covers list-element validators.
	- Descriptions are left out of the dump.
- [ ] **Step 4: Run** the same command. Expected: PASS.
- [ ] **Step 5: Generate.** Add `//go:generate go run ./tools/schemadump -o schema/provider.json` above the `tfplugindocs` line in `generate.go`, then run `GOWORK=off go generate ./...`.
- [ ] **Step 6: Check the dump in CI.** In the `docs` job of `ci.yaml`, check `docs/` and `schema/` for a diff, and name both folders in the error.

### Task 2: Schema diff

**Files:**
- Create: `internal/schemadump/diff.go`, `internal/schemadump/diff_test.go`, `tools/schemadiff/main.go`

**Interfaces:**
- Consumes: `Dump` and `Read` from Task 1.
- Produces:
	```go
	type Class string
	const (Patch Class = "patch"; Minor Class = "minor"; Breaking Class = "breaking")
	func Classify(old, new Dump) (Class, []string)
	```
	`go run ./tools/schemadiff OLD NEW` prints the class on stdout and the reasons on stderr. It exits 0 for every class, and 2 on a read error.

- [ ] **Step 1: Write the failing test.** `TestClassify` has one row for each line of the spec's "Schema diff" table. Add three more rows:
	- A child added under a nested attribute gives `minor`.
	- An enum constraint removed entirely gives `minor`.
	- One `minor` change plus one `breaking` change gives `breaking`.
	- Add one data-source row and one provider-schema row.
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/schemadump -run TestClassify -v`. Expected: FAIL.
- [ ] **Step 3: Implement `Classify`.** Tightening is `breaking`, and relaxing is `minor`. The highest class wins.
- [ ] **Step 4: Run** the test again. Expected: PASS. Then run `GOWORK=off go run ./tools/schemadiff schema/provider.json schema/provider.json`. Expected: prints `patch`.

### Task 3: Version compare and tag on merge

**Files:**
- Create: `tools/semvercmp/main.go`, `tools/semvercmp/main_test.go`
- Create: `.github/scripts/next-version.sh`, `.github/scripts/next-version_test.sh`
- Create: `.github/workflows/tag.yaml`

**Interfaces:**
- Produces:
	- `go run ./tools/semvercmp A B` prints `-1`, `0`, or `1` using `semver.Compare`. It exits 2 on an invalid version.
	- `next-version.sh <last-tag> <class>` prints the next tag.

- [ ] **Step 1: Write the failing tests.**
	- `TestCompare`:
		- `v2.26.9` compared with `v2.26.9-0.20261201000000-abcdef123456` gives `1`.
		- `v2.26.8` compared with `v2.26.31` gives `-1`.
		- `v2.26.8` compared with itself gives `0`.
		- `latest` exits 2.
	- `next-version_test.sh`:
		- `v0.7.0` with `patch` or `minor` gives `v0.7.1`, and with `breaking` gives `v0.8.0`.
		- `v1.2.3` gives `v1.2.4`, `v1.3.0`, or `v2.0.0`.
		- A bad tag or class exits 1.
- [ ] **Step 2: Run** both tests. Expected: FAIL. Implement both. Run them again. Expected: PASS. `shellcheck` prints nothing.
- [ ] **Step 3: Write `tag.yaml`.**
	- Triggers: push to `main`, and `workflow_dispatch`. Settings: `concurrency: { group: tag, cancel-in-progress: false }`.
	- Steps, in order:
		1. Preflight (Task 4).
		2. Create the App token.
		3. Check out with the App token and `fetch-depth: 0`.
		4. Run `setup-go`.
		5. Set `last=$(git describe --tags --abbrev=0 --match 'v*')`.
		6. Exit 0 when `git diff --quiet "$last" HEAD -- go.mod go.sum main.go internal`.
		7. Run `schemadiff` on `git show "$last:schema/provider.json"` and `schema/provider.json`. When the old file is missing, use `patch`.
		8. Run `next-version.sh`, then push the tag.
		9. On failure, run `alert.sh`.
- [ ] **Step 4: Run** `actionlint .github/workflows/tag.yaml`. Expected: no output.

### Task 4: Alerts, preflight, release alert, and CEL tripwires

**Files:**
- Create: `.github/scripts/alert.sh`, `.github/scripts/alert_test.sh`
- Modify: `.github/workflows/ci.yaml`, `.github/workflows/pipeline.yaml`, `.golangci.yml`

**Interfaces:**
- Produces:
	- `alert.sh <title> <body>` comments on the open issue whose title matches exactly. Otherwise it opens an issue with label `provider-alert`.
	- The preflight step is the first step of every job that uses the App:
		```yaml
		- name: Fail when the dev-bot secrets are not visible to this run
		  env: { APP_ID: "${{ secrets.F_GH_DEV_BOT_APP_ID }}" }
		  run: test -n "$APP_ID" || { echo "::error::F_GH_DEV_BOT_APP_ID is empty. Add this repo to the org secret's selected repositories, in both the Actions and the Dependabot secret stores."; exit 1; }
		```

- [ ] **Step 1: Copy the alert script.** Copy core `hack/ghalert/alert.sh` and `alert_test.sh` into `.github/scripts`, using label `provider-alert`. Run `bash .github/scripts/alert_test.sh`. Expected: PASS.
- [ ] **Step 2: Add the preflight step** as the first step of every job in `ci.yaml` and `pipeline.yaml`.
- [ ] **Step 3: Alert on a failed release.** Add a final step to `pipeline.yaml`: `if: failure()`, then run `alert.sh "release ${GITHUB_REF_NAME} failed" "<run url>"`, with `permissions: issues: write`.
- [ ] **Step 4: Add the CEL tripwires.** Enable `forbidigo` with `analyze-types: true` and two patterns:
	```yaml
	forbidigo:
	  analyze-types: true
	  forbid:
	    - pattern: '^cel\.ParseExpression$'
	      pkg: '^github.com/fianulabs/core/v2/external/pkg/cel$'
	      msg: send CEL to the server unchanged; core owns CEL handling (incident 2026-12-10)
	    - pattern: '^entities\.Policy\.Prepare$'
	      pkg: '^github.com/fianulabs/core/v2/external/db/types/fianu/entities$'
	      msg: Prepare rewrites CEL; the server prepares policies
	```
	The exact `forbidigo` spelling for a method with `analyze-types` is not pinned here. Step 5 is the contract: change the patterns until Step 5 fails as stated.
- [ ] **Step 5: Verify the tripwires.** Add a call to `(&fianu_entities.Policy{}).Prepare()` in `internal/resources/policy/variations.go`, then run `~/go/bin/golangci-lint run ./internal/resources/policy/...`. Expected: a `forbidigo` error. Repeat with `cel.ParseExpression("x")`. Expected: a `forbidigo` error. Remove both calls.
- [ ] **Step 6: Run** `actionlint`. Expected: no output.

### Task 5: Registry check

**Files:**
- Create: `.github/scripts/registry-has.sh`, `.github/scripts/registry-has_test.sh`
- Create: `.github/workflows/registry-check.yaml`

**Interfaces:**
- Produces: `registry-has.sh <version-without-v> [tries] [sleep-seconds]` exits 0 when `https://registry.terraform.io/v1/providers/fianulabs/fianu/versions` lists the version. It exits 1 after the given number of misses. Defaults: 30 tries and 60 seconds. `REGISTRY_URL` overrides the URL.

- [ ] **Step 1: Write the failing test.** Serve JSON with `python3 -m http.server`. Cases:
	- A listed version exits 0.
	- A missing version with `tries=2` and `sleep=0` exits 1.
- [ ] **Step 2: Implement** with `curl -fsS` and `jq -e`. Run the test. Expected: PASS.
- [ ] **Step 3: Write `registry-check.yaml`.**
	- Triggers: `workflow_run` on `release`, type `completed`, with no conclusion filter, and `workflow_dispatch` with input `tag`.
	- Steps, in order:
		1. Set `tag` from the input or from `workflow_run.head_branch`.
		2. When the run's conclusion is not `success`, alert `release <tag> failed` and exit 1.
		3. Run `registry-has.sh "${tag#v}"`.
		4. Run `terraform init` against a generated `main.tf` pinned to `= ${tag#v}`.
		5. On failure, alert `release <tag> is not on the Terraform Registry`.
- [ ] **Step 4: Run** `actionlint`. Expected: no output.

### Task 6: Core-key coverage, tooling and two entities

**Files:**
- Create: `internal/coverage/coverage.go`, `internal/coverage/coverage_test.go`, `internal/coverage/types.go`
- Create: `tools/coverage/main.go`, `schema/coverage.json`

**Interfaces:**
- Consumes: `schemadump.Read`, to check that `tf:` targets exist.
- Produces:
	```go
	package coverage
	// Types maps each Terraform resource to the core struct it deploys. Provider-owned until Plan 2.
	var Types = map[string]any{"fianu_index": fianu_entities.Index{}, "fianu_policy": fianu_entities.Policy{}, /* one line per resource */}
	func CoreKeys(t reflect.Type) []string // sorted dotted JSON paths
	type File map[string]map[string]string // resource → key path → "tf:<attr path>" | "omit:<reason>"
	func Missing(f File, d schemadump.Dump) []string // "<resource> <key>: <problem>", sorted
	```
	`go run ./tools/coverage -init <resource>` adds entries for one resource. A key whose `snake_case` path exists in the dump gets `tf:`. Any other key gets `omit:TODO`.

- [ ] **Step 1: Write the failing tests.**
	- `TestCoreKeys`: a sample struct gives the expected paths for these cases:
		- A `json:"-"` field is skipped.
		- An `omitempty` key is kept.
		- An embedded struct is flattened.
		- `json.RawMessage` and `map[string]any` are leaves.
		- A slice of structs gives `parent.child`.
		- Fields of the shared envelope type go under `_envelope`.
	- `TestMissing`: these cases each produce one problem:
		- A key with no entry.
		- An entry with no key, which is stale.
		- `omit:` with an empty reason.
		- `omit:TODO`.
		- A `tf:` path that is not in the dump.
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/coverage -run 'TestCoreKeys|TestMissing' -v`. Expected: FAIL. Implement. Run it again. Expected: PASS.
- [ ] **Step 3: Write `TestCoverage`.** It reads `schema/coverage.json` and `schema/provider.json` and fails with the `Missing` output.
- [ ] **Step 4: Fill two entities.** Run `-init` for `fianu_index` and `fianu_policy`. Replace every `omit:TODO` with a real reason, such as `omit:server-assigned UUID` or `omit:read-only timestamp`. A key that users should set but cannot is a gap. Record it as `omit:gap — not exposed yet` and list it in the summary you hand back.
- [ ] **Step 5: Run** `GOWORK=off go test ./internal/coverage -run TestCoverage -v`. Expected: PASS for those two resources. Every other resource reports `no entry`, which Task 7 fills.

### Task 7: Coverage for the remaining resources

- [ ] **Step 1: Fill the rest.** Run `-init` for the other 13 resources and fill every reason, as in Task 6 Step 4. Struct types with a custom `MarshalJSON` (controls, policy, standard, targets, entity template, attestation block schema) are covered by reflection only. Add register entry K13, "coverage by reflection can miss custom wire keys until Plan 2's round-trip test".
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/coverage -run TestCoverage -v`. Expected: PASS.

### Task 8: The register and its enforcement

**Files:**
- Create: `docs/provider-logic.md`
- Create: `internal/provider/register_test.go`

**Interfaces:**
- Produces: `docs/provider-logic.md` with the spec's register table, plus K13. Each row starts with its ID in bold, for example `| **K5** |`.

- [ ] **Step 1: Write the failing test.** `TestValidatorsComeFromCore` parses every non-test `.go` file under `internal/` with `go/parser`. It fails when either of these lacks a `// provider-logic: <ID>` comment on the line above, or names an ID that is not in `docs/provider-logic.md`:
	- A `stringvalidator.OneOf` call with an argument that is a string literal, or a spread of a provider-local identifier.
	- A `ValidateConfig` method.
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/provider -run TestValidatorsComeFromCore -v`. Expected: FAIL. The output lists about 20 `OneOf` sites and 6 `ValidateConfig` methods.
- [ ] **Step 3: Write the register.** Write `docs/provider-logic.md`, and add markers only to the sites the register lists as Keep: K5 in `policy/resource.go:164` and K7 in `control_test/action.go:108`. Tasks 9 and 10 clear the rest.

### Task 9: Replace hand-typed enums with core constants (D4)

**Files:**
- Modify: `internal/resources/base/sources.go`, `base/criteria.go`, `base/approvals.go`, `internal/resources/notification/enums.go`, `internal/resources/reporttemplate/resource.go`, `internal/resources/policy/variations.go`, `internal/resources/platform/detail.go`, `internal/resources/form/resource.go`, `internal/resources/instance/resource.go`

- [ ] **Step 1: Replace each list.** For each `OneOf` site that Task 8 reported:
	- When core exports the values, use core's typed constants or list. For example, `variables.Recipients()` and `variables.Channels()` for notification, and `fianu_entities.IndexCombineAnd` and `IndexCombineOr` for `combine_with`.
	- When core has no constants, delete the validator. The server validates. The report template's `pdf`, `html`, and `json` list goes this way.
	- Delete `approvalSubjectTypes` and the lists in `notification/enums.go` along with their sites.
- [ ] **Step 2: Run** `GOWORK=off go test ./internal/provider -run TestValidatorsComeFromCore -v`. Expected: only the six `ValidateConfig` reports remain.
- [ ] **Step 3: Classify the change.** Run `GOWORK=off go generate ./...`, then `go run ./tools/schemadiff <(git show HEAD:schema/provider.json) schema/provider.json`. Expected: `minor`, because enums only grow or are removed whole.
- [ ] **Step 4: Run the affected tests.** Run each touched package's tests with `-run TestAcc<Entity>`. Expected: PASS.

### Task 10: Classify the six `ValidateConfig` methods (D5), and fix D3 and D6

**Files:**
- Modify: the six `ValidateConfig` methods, `internal/resources/policy/variations.go`, `internal/resources/base/` (new `deploy.go`), and every resource that calls `DeployEntityFile`

**Interfaces:**
- Produces: `func base.Deploy(ctx context.Context, c *sdk.Client, t db_vars.EntityType, path string, entity any, dryRun bool) (*transportv1.DeployEntityFileResponse, error)`. It marshals the entity, sets `DeploymentMode: DeploymentModeOverwrite`, and calls `DeployEntityFile`. The type and path are explicit because report template and the gate's `gate_control` do not carry them reliably on the entity.

- [ ] **Step 1: Classify each `ValidateConfig` rule.**
	- A rule about Terraform attribute shape stays, with a new register entry K14 and up and a marker. For example, "set exactly one of these two attributes" is attribute shape.
	- A rule that restates a server check is deleted.
	- List each decision in the register.
- [ ] **Step 2: Fix D3.** Change the policy body attribute to `CustomType: jsontypes.NormalizedType{}`, and delete the `{}` fallback in `parsePolicyDetail`. Write `TestAccFianuPolicy_InvalidJSONFails`, which expects an `Invalid JSON` error.
- [ ] **Step 3: Fix D6.** Route every deploy through `base.Deploy`. Write `TestAccFianuControl_SendsOverwrite`, in which the control stub records `deploymentMode` and expects `overwrite`.
- [ ] **Step 4: Run** `TestValidatorsComeFromCore`, the two new tests, and `-run TestAcc<Entity>` for each touched package. Expected: PASS.

### Task 11: The sync workflow

**Files:**
- Create: `.github/scripts/prod-core-version.sh`, `.github/scripts/prod-core-version_test.sh`
- Create: `.github/scripts/sync-push.sh`, `.github/scripts/sync-push_test.sh`
- Create: `.github/workflows/core-sync.yaml`
- Modify: `.github/dependabot.yml`

**Interfaces:**
- Produces:
	- `prod-core-version.sh` prints the core tag of the last successful production rollout. It works in four steps:
		1. List `deploy-prod.yaml` runs in `fianulabs/core-deploy` with `gh run list -w deploy-prod.yaml -s success --json databaseId,headSha -L 50`.
		2. Take the newest run whose jobs named `Deploy PROD / …` all concluded `success`. Use `gh api repos/fianulabs/core-deploy/actions/runs/<id>/jobs`.
		3. Read `envs/prod/values-image.yaml` at that run's `headSha` with `gh api …/contents/…?ref=<sha>`, and print `.console.service.image.tag`.
		4. Exit 1 with `cannot read fianulabs/core-deploy: <error>` when `gh` fails, or when the tag does not match `^v2\.[0-9]+\.[0-9]+$`.
	- `sync-push.sh <bot-login> <want>` force-pushes `HEAD` to `sync/core` when the remote branch is missing, or holds only commits by `<bot-login>` since `origin/main`. Otherwise it runs `gh pr comment sync/core --body "Production now runs <want>. This branch has commits from people, so the bot left it alone. Merge it, and the next run syncs."` and exits 0.

- [ ] **Step 1: Write `prod-core-version_test.sh`** with a stub `gh`. Cases:
	- The newest successful run has all `Deploy PROD` jobs successful. It prints that run's tag.
	- The newest run's deploy jobs were skipped, as with a closed PR that was not a promotion. It uses the next run.
	- `gh` fails. It exits 1, and stderr names `fianulabs/core-deploy`.
	- The tag is `latest`. It exits 1.
- [ ] **Step 2: Write `sync-push_test.sh`** with throwaway repos: a bare origin, a bot clone, and a human clone. Cases:
	- No branch: the bot pushes.
	- Only bot commits: the bot force-pushes.
	- A human commit is on the branch: the branch is unchanged, and the stub `gh` logged `pr comment`.
- [ ] **Step 3: Run** both tests. Expected: FAIL. Implement. Run them again. Expected: PASS. `shellcheck` prints nothing.
- [ ] **Step 4: Write `core-sync.yaml`.**
	- Triggers: `repository_dispatch` with types `[core-release]`, cron `17 6 * * *`, and `workflow_dispatch`. Settings: `concurrency: { group: core-sync, cancel-in-progress: true }`.
	- Steps, in order, all with `GOWORK=off`:
		1. Preflight.
		2. Create an App token for `terraform-provider-fianu`, `core`, and `core-deploy`.
		3. Check out and run `setup-go`.
		4. Set `want` from `prod-core-version.sh` and `have` from `go list -m`. When `semvercmp "$want" "$have"` prints `-1` or `0`, print a notice and exit 0.
		5. Run `go get github.com/fianulabs/core/v2@$want` and `go mod tidy`.
		6. Set `class=breaking` and `reasons=build`. When `go build ./...` and `go generate ./...` pass, set `class` from `schemadiff`. When `go test ./internal/coverage -run TestCoverage` fails, set `class=breaking` and keep its output as `reasons`.
		7. Run the path guard: fail when the change touches anything except `go.mod`, `go.sum`, `schema/provider.json`, and `docs/`.
		8. Commit as the App bot user, then run `sync-push.sh`.
		9. Create or edit the PR. The body is `Core <want> (last successful production rollout). Schema class: <class>.`. When the class is `breaking`, add the coverage output as a list of core keys and `Needs a human: expose each key or add an omit entry with a reason in schema/coverage.json.`
		10. On failure, alert.
- [ ] **Step 5: Ignore core in Dependabot.** In `dependabot.yml`, replace the `fianulabs-sdk` group with `ignore: [{ dependency-name: "github.com/fianulabs/*" }]`.
- [ ] **Step 6: Run** `actionlint` and `shellcheck`. Expected: no output.

### Task 12: Pin actions, and give Dependabot the secrets

**Files:**
- Modify: every file in `.github/workflows/`, and `.github/actions/setup-go/action.yaml`

- [ ] **Step 1: Pin every action.** Pin every `uses:` that is not a local `./` path to a full 40-character commit SHA, with a `# vX.Y.Z` comment. Find the latest release with `gh api repos/<o>/<r>/releases/latest --jq .tag_name`, and its SHA with `gh api repos/<o>/<r>/commits/<tag> --jq .sha`.
- [ ] **Step 2: Check.** Run `rg -nP 'uses:\s+(?!\./)\S+@(?![0-9a-f]{40}\b)' .github`. Expected: no output.
- [ ] **Step 3: Admin task.**
	1. Create a read-only GitHub App with `contents: read`, installed on `core` and this repo. Add `F_GH_READ_APP_ID` and `F_GH_READ_APP_PRIVATE_KEY` as org secrets in the Actions and Dependabot stores, with visibility "selected" and this repo selected.
	2. Create the repo environment `automation` with deployment branches `main` only. Add the dev-bot App's ID and key to it as `BOT_APP_ID` and `BOT_PRIVATE_KEY`.
	3. Remove this repo from the `F_GH_DEV_BOT_*` org secrets' selected repositories.

### Task 13: Find why the Registry skipped v0.7.0

- [ ] **Step 1: Read the webhook deliveries.** Run `gh api repos/fianulabs/terraform-provider-fianu/hooks` to find the Registry hook. Then run `gh api …/hooks/<id>/deliveries` and look for the `release` event of v0.7.0. Record the response status and body. This needs repo admin, so the user may run it.
- [ ] **Step 2: Compare releases.** Compare the v0.6.0 and v0.7.0 release assets: names, `terraform-registry-manifest.json` protocol versions, and the signing key ID (`gpg --list-packets` on `SHA256SUMS.sig`) against the key registered in the Registry.
- [ ] **Step 3: Record the outcome.**
	- If the cause can be fixed, fix it and rerun `registry-check` for `v0.7.0`. Expected: PASS.
	- Otherwise, add register entry K12, "Registry ingestion is not reliable; the alert asks a human to Resync". Set the alert text to name K12.

- [ ] **Gate A:** The user commits Tasks 1 to 13 and merges them to `main`.
	- Expected: `tag.yaml` pushes `v0.7.1` (Tasks 9 and 10 change `internal/`). The release and `registry-check` pass, or K12 alerts.
	- The user adds `core-deploy` to the dev-bot App installation.

### Task 14: First sync and release

- [ ] **Step 1: Run the sync.** Run `gh workflow run core-sync.yaml`. Expected: a PR opens with the production version, which was `v2.26.31` on 2026-12-14. The build is clean, and `schemadiff` is `minor`. `TestCoverage` fails on the keys core added since `v2.24.29`, at least:
	- `fianu_control detail.updatesReleaseStatus`
	- `fianu_gate detail.updatesReleaseStatus`
	- `fianu_instance detail.mock`
	- `fianu_report_template detail.document`

	The PR is therefore `breaking`, and its body lists the keys.
- [ ] **Step 2: Decide each key in a normal PR to `main`.** `sync/core` is bot-only. Branch from `main` and cherry-pick the bot's commit. For each key, either expose it in the handwritten resource, with a test that asserts the wire key, or add an `omit:` entry with a reason. Open a reviewed PR. Expected: CI is green. After the merge, the next sync run finds the pin at production and closes the stale `sync/core` PR.
- [ ] **Gate B:** The user merges. Expected: a tag, a release, and a Registry listing, or the K12 alert.

### Task 15: Production dispatch from core-deploy

**Files:**
- Modify: `core-deploy/.github/workflows/deploy-prod.yaml`

- [ ] **Step 1: Add the job `notify-provider`.**
	- Settings: `needs: [deploy]` and `if: ${{ needs.deploy.result == 'success' && inputs.dry_run != true }}`.
	- Steps: create the App token for `terraform-provider-fianu`, then run `gh api repos/fianulabs/terraform-provider-fianu/dispatches -f event_type=core-release`. Pin the token action by SHA.
- [ ] **Step 2: Run** `actionlint`. Expected: no output.
- [ ] **Gate C:** The user merges in core-deploy. The next successful rollout starts a `core-sync` run.

### Task 16: Watchdog

**Files:**
- Create: `.github/scripts/sync-stale.sh`, `.github/scripts/sync-stale_test.sh`
- Create: `.github/workflows/core-sync-watchdog.yaml`

**Interfaces:**
- Produces: `sync-stale.sh` prints one reason per line and exits 1 when it finds any. It checks these conditions:
	- No `core-sync` run succeeded in 48 hours.
	- An open `sync/core` PR is older than 48 hours.
	- The latest `v*` tag has no successful `release` run.
	- `registry-has.sh <latest> 1 0` fails.

	`NOW` overrides the clock.

- [ ] **Step 1: Write the failing test** with stub `gh` and `curl`. There is one case per condition, plus an all-clear case.
- [ ] **Step 2: Run** the test. Expected: FAIL. Implement. Run it again. Expected: PASS.
- [ ] **Step 3: Write the workflow.** It runs on cron `47 7 * * *` and by hand. On failure it runs `alert.sh "provider is behind production core" "<reasons> <run url>"`.

### Task 17: Contract tenant and auth

**Files:**
- Create: `internal/contract/live_test.go`

**Interfaces:**
- Produces:
	- `liveFactories(t)` skips unless `FIANU_CONTRACT=1`. It reads `FIANU_HOST`, `FIANU_CLIENT_ID`, `FIANU_CLIENT_SECRET`, and `FIANU_TOKEN_URL`.
	- `prefix(t)` returns `tfc.<GITHUB_RUN_ID or unix seconds>.`.

- [ ] **Step 1: User task.** Create a dedicated fianu-dev tenant, OIDC client credentials, and a GitHub environment `contract` limited to `main` and `sync/core`. Seed property `application_exposure` (`list_string`) on asset type `application`.
- [ ] **Step 2: Write `TestLive_Auth`.** It reads `data "fianu_control"` at `prefix(t)+"missing"` and expects `control "<path>" not found`.
- [ ] **Step 3: Run** with the credentials exported. Expected: PASS. Without `FIANU_CONTRACT`, expected: SKIP.

### Task 18: Live index contract

- [ ] **Step 1: Write `TestLive_Index`.**
	1. Apply the incident expression `$application.properties.application_exposure.(list_string).exists(v, v in ['Internet-Facing'])`.
	2. Run a plan that must be empty.
	3. Remove `description` and apply. Fetch the index and check that `description` is gone, which proves D6.
	4. Apply a broken expression and expect `F_40001`.
- [ ] **Step 2: Add the `contract` job to `ci.yaml`.** It uses `environment: contract` and runs on pushes and same-repo PRs.

### Task 19: Rulesets and auto-merge

**Files:**
- Modify: `.github/workflows/core-sync.yaml`
- Create: `.github/rulesets/main.json`

- [ ] **Step 1: Turn on auto-merge.** After the PR step in `core-sync.yaml`, add `[ "$CLASS" = breaking ] || gh pr merge sync/core --auto --squash`.
- [ ] **Step 2: Write the rulesets.**
	- `main.json`: required checks with no bypass: `build + vet`, `golangci-lint`, `tests (TF_ACC)`, `docs are up to date`, and `contract`.
	- `main-review.json`: one required review, and stale approvals are dismissed on push. The dev-bot App can bypass it in `pull_request` mode only.
	- `sync-core.json`: only the dev-bot App may create, update, or delete `sync/core`. Auto-merge acts as the App, so a person's commit on that branch would otherwise merge unreviewed.
	- Every pull-request CI job mints its App token with `permission-contents: read`, so code in a PR cannot use the bypass.
	- The admin substitutes `__APP_ID__` and applies each file with `gh api repos/fianulabs/terraform-provider-fianu/rulesets --input <file>`.
- [ ] **Gate D:** The admin applies the rulesets and turns on **Allow auto-merge**.
- [ ] **Step 3: Verify.** Expected:
	- After the next promotion, a `patch` or `minor` sync merges, tags, and lists on the Registry with no human step.
	- A Dependabot PR's checks pass, thanks to Task 12's secrets.

## Done when

- A successful production rollout leads to a Registry release with no human step, or to one red `sync/core` PR and an alert issue. This includes a new core key with no coverage decision.
- `docs/provider-logic.md` lists every provider rule, and `TestValidatorsComeFromCore` and `TestCoverage` pass.
- The watchdog is green.
