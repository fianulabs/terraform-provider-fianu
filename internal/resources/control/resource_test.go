// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package control_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"
	fianutesting "github.com/fianulabs/core/v2/external/db/types/fianu/testing/v1.0.0"
	db_vars "github.com/fianulabs/core/v2/external/db/variables"
	pkgvariables "github.com/fianulabs/core/v2/external/pkg/variables"
	transportv1 "github.com/fianulabs/core/v2/external/transport/http/v1"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/joshdk/go-junit"

	"github.com/fianulabs/terraform-provider-fianu/internal/provider"
)

// TestAccFianuControl_CreateReadDestroy is the headline acceptance test for
// fianu_control. It exercises:
//
//   - Create  → Deploy hits the stub Console with the expected payload
//   - Read    → FetchControl populates state with server-side fields
//   - Plan    → re-running terraform plan after apply yields zero diff
//     (proves the idempotency contract end-to-end through the
//     terraform-plugin-framework)
//   - Destroy → ArchiveEntity is called with the resource's UUID
//
// The test stands up a single httptest server impersonating Console; the
// stub serves /entities/artifacts/deploy, /controls/<key>, and the archive
// PUT path. Each handler records call counts for post-test assertions.
func TestAccFianuControl_CreateReadDestroy(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	// Trailing slash means "use the empty base path" — disables the provider's
	// default /api prefix so the stub doesn't need to mount routes under /api.
	t.Setenv("FIANU_HOST", stub.server.URL+"/")
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: testAccConfigBasicControl,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fianu_control.example", "path", "test.control.basic"),
					resource.TestCheckResourceAttr("fianu_control.example", "name", "Basic Test Control"),
					resource.TestCheckResourceAttr("fianu_control.example", "detail.full_name", "Basic Test Control"),
					resource.TestCheckResourceAttr("fianu_control.example", "detail.display_key", "BTC"),
					resource.TestCheckResourceAttrSet("fianu_control.example", "uuid"),
					resource.TestCheckResourceAttr("fianu_control.example", "id", "control/test.control.basic"),
				),
			},
			{
				Config: testAccConfigBasicControl,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})

	if stub.deployHits.Load() < 1 {
		t.Fatalf("expected /entities/artifacts/deploy to be called, got %d", stub.deployHits.Load())
	}
}

// TestAccFianuControl_SendsOverwrite guards D6: without a deployment mode the
// server applies a partial update, so an attribute removed from HCL stays set.
// The second step removes description: the update must be an overwrite that
// carries no description, and the plan after it must be empty.
func TestAccFianuControl_SendsOverwrite(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL+"/")
	t.Setenv("FIANU_TOKEN", "test-bearer")

	withoutDescription := strings.Replace(testAccConfigBasicControl, `description = "Acceptance-test fixture"`, "", 1)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{Config: testAccConfigBasicControl},
			{
				Config: withoutDescription,
				Check: func(*terraform.State) error {
					if got := stub.deploymentMode.Load(); got != transportv1.DeploymentModeOverwrite {
						return fmt.Errorf("deploymentMode = %v, want %q", got, transportv1.DeploymentModeOverwrite)
					}
					c, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
					if c == nil || c.Detail.Control == nil {
						return fmt.Errorf("no control captured from the update")
					}
					if d := c.Detail.Control.Description; d != nil && *d != "" {
						return fmt.Errorf("update still sent description %q after it was removed from config", *d)
					}
					return nil
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccFianuControl_SendsConfigAsWritten guards against core's control
// builder rewriting what the user wrote. A lowercase display_key must come
// back unchanged, or apply fails with "inconsistent result". An asset with no
// cardinality must go out as core's default, and a case with no enabled must
// go out enabled, as the schema documents.
func TestAccFianuControl_SendsConfigAsWritten(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL+"/")
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{{
			Config: `
provider "fianu" {}

resource "fianu_control" "example" {
  path = "test.control.as_written"
  name = "As Written"
  detail = {
    full_name   = "As Written"
    display_key = "aswr"
    assets      = [{ type = "module" }]
    evaluation  = [{ type = "rule", content = "package rule" }]
  }
}
`,
			Check: resource.TestCheckResourceAttr("fianu_control.example", "detail.display_key", "aswr"),
		}},
	})

	c, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if c == nil || c.Detail.Control == nil || len(c.Detail.Assets) != 1 || len(c.Detail.Evaluation) != 1 {
		t.Fatalf("captured control = %+v, want one with control info, one asset and one case", c)
	}
	if got := c.Detail.Control.DisplayKey; got != "aswr" {
		t.Errorf("wire displayKey = %q, want %q", got, "aswr")
	}
	if got := c.Detail.Assets[0].Cardinality; got != db_vars.CardinalityAll {
		t.Errorf("wire cardinality = %q, want %q", got, db_vars.CardinalityAll)
	}
	if !c.Detail.Evaluation[0].Enabled {
		t.Error("a case written without enabled went out disabled, but the schema says it defaults to true")
	}
}

const testAccConfigBasicControl = `
provider "fianu" {}

resource "fianu_control" "example" {
  path = "test.control.basic"
  name = "Basic Test Control"
  detail = {
    full_name   = "Basic Test Control"
    display_key = "BTC"
    description = "Acceptance-test fixture"
  }
}
`

// protoV6Factories returns the protocol-v6 factories required by
// terraform-plugin-testing. The provider is constructed fresh per test run.
func protoV6Factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"fianu": providerserver.NewProtocol6WithError(provider.New("test")()),
	}
}

// consoleStub is a single httptest server that fakes the Console endpoints
// the provider exercises. Routes:
//
//   - POST /entities/artifacts/deploy → returns action="created" then
//     "skipped" for repeats (mirrors the real idempotency gate)
//   - GET  /controls/{key}            → returns a Control with the same
//     identity the deploy stored
//   - DELETE /archive/<type>/<uuid>   → archive
//
// The stub records call counts on each path AND captures the most recent
// deployed entity (decoded from X-Fianu-Raw-Content) so tests can assert on
// the wire payload directly.
type consoleStub struct {
	server      *httptest.Server
	deployHits  atomic.Int32
	fetchHits   atomic.Int32
	archiveHits atomic.Int32
	testHits    atomic.Int32

	// stored remembers the most recently deployed response so subsequent reads
	// reflect the just-applied state.
	stored atomic.Value // *transportv1.DeployEntityFileResponse

	// capturedEntity is the most recent *fianu_entities.Control decoded from
	// the X-Fianu-Raw-Content header. Tests inspect this to verify the HCL
	// translated into the expected entity payload.
	capturedEntity atomic.Value // *fianu_entities.Control
	// capturedRawContent is the raw bytes that were base64-decoded from the
	// header. Useful for asserting evaluation[].content round-trips byte-for-byte.
	capturedRawContent atomic.Value // []byte

	// capturedTestEntity is the most recent *fianu_entities.Control decoded
	// from the X-Fianu-Raw-Content header on a /entities/artifacts/test call.
	// Lets action-trigger tests assert which entity the action ran against.
	capturedTestEntity atomic.Value // *fianu_entities.Control

	// deploymentMode is the deploymentMode of the most recent deploy request.
	deploymentMode atomic.Value // transportv1.DeploymentMode
}

func newConsoleStub(t *testing.T) *consoleStub {
	t.Helper()
	stub := &consoleStub{}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/entities/artifacts/deploy", func(w http.ResponseWriter, r *http.Request) {
		stub.deployHits.Add(1)

		// Pull the General envelope (for path echo-back), raw entity JSON
		// (for byte-for-byte assertions), and decoded Control (for shape
		// assertions) out of the multipart form in one pass.
		req, rawBytes, entity := decodeMultipartEntity(r)
		stub.deploymentMode.Store(req.DeploymentMode)
		path := ""
		if req.General.Path != nil {
			path = *req.General.Path
		}
		entityName := ""
		if rawBytes != nil {
			stub.capturedRawContent.Store(rawBytes)
		}
		if entity != nil {
			stub.capturedEntity.Store(entity)
			entityName = entity.Name
		}

		// Second deploy with same content is a no-op per the real gate; the
		// stub mimics that by inspecting the system-hash header against the
		// prior call.
		action := "created"
		if prior := stub.stored.Load(); prior != nil {
			pr := prior.(*transportv1.DeployEntityFileResponse)
			if pr.Metadata != nil && pr.Metadata.ContentHash == r.Header.Get(pkgvariables.XFianuCISystemHash) {
				action = "skipped"
			} else {
				action = "updated"
			}
		}

		// Echo the deployed entity's name back so the provider's hydrate path
		// doesn't overwrite the user-authored value with a stub-side default.
		respName := entityName
		if respName == "" {
			respName = "Basic Test Control"
		}
		resp := &transportv1.DeployEntityFileResponse{
			Message: "ok",
			Metadata: &transportv1.DeploymentMetadata{
				Action:      action,
				ContentHash: r.Header.Get(pkgvariables.XFianuCISystemHash),
				EntityID:    "test-uuid-fixed",
				Path:        path,
				Name:        respName,
				Version:     "1",
				EntityType:  "control",
			},
		}
		stub.stored.Store(resp)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/entities/controls/", func(w http.ResponseWriter, r *http.Request) {
		stub.fetchHits.Add(1)
		key := strings.TrimPrefix(r.URL.Path, "/api/entities/controls/")
		w.Header().Set("Content-Type", "application/json")

		// Echo back the most recently deployed entity so Read doesn't drift
		// against the user's HCL. Falls back to a vanilla fixture for tests
		// that fetch before any deploy lands.
		if captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control); captured != nil {
			out := *captured // shallow copy is fine — we only mutate top-level
			out.UUID = "test-uuid-fixed"
			out.Type = "control"
			out.Version.Semantic = "1"
			out.Version.UUID = "version-uuid"
			out.Version.Status = "active"
			out.Version.State = "published"
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		_, _ = fmt.Fprintf(w, `{
  "uuid":"test-uuid-fixed",
  "name":"Basic Test Control",
  "path":%q,
  "type":"control",
  "version":{"semantic":"1","uuid":"version-uuid","status":"active","state":"published"},
  "detail":{"control":{"fullName":"Basic Test Control","displayKey":"BTC","description":"Acceptance-test fixture"}}
}`, key)
	})

	// /entities/artifacts/test is what fianu_control_test.Invoke hits. The
	// real server unpacks the entity, runs its rego rules against bundled
	// input/data fixtures, and returns a report. The stub captures the entity
	// and returns a single passing case so action_trigger tests can assert the
	// action ran without tripping the action's failure diagnostic.
	//
	// The report is built from the server's own types (testing.TestReport is a
	// junit.Suite) rather than a hand-written map. A hand-written fixture here
	// previously encoded JUnit *XML* element names — testsuites/testcase —
	// which the wire format never uses, and matched an action that parsed the
	// same wrong keys, so the action counted zero cases and passed regardless.
	mux.HandleFunc("/api/entities/artifacts/test", func(w http.ResponseWriter, r *http.Request) {
		stub.testHits.Add(1)

		var path, name string
		if _, _, entity := decodeMultipartEntity(r); entity != nil {
			stub.capturedTestEntity.Store(entity)
			path = entity.Path
			name = entity.Name
		}

		report := fianutesting.NewTestReport(name, map[string]string{"path": path})
		report.Suites = append(report.Suites, junit.Suite{
			Name:  path + "-tests",
			Tests: []junit.Test{{Name: "occ_case_1", Classname: "rule", Status: junit.StatusPassed}},
		})
		closed := report.Close()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(transportv1.TestEntityFileResponse{
			Path:   path,
			Name:   name,
			Report: &closed,
		})
	})

	// ArchiveControl hits DELETE /api/entities/archive/control/<uuid>. Match
	// anything under that prefix to keep the stub forgiving.
	mux.HandleFunc("/api/entities/archive/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			stub.archiveHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"archived"}`))
			return
		}
		http.NotFound(w, r)
	})

	stub.server = httptest.NewServer(mux)
	return stub
}

// decodeMultipartEntity pulls everything the stub needs from a deploy/test
// request in one pass. The provider sends multipart/form-data with two parts:
//
//   - `payload` form field — JSON-marshalled DeployEntityFileRequest (carries
//     the General envelope with entity_type / path / version).
//   - `file` file part (filename `entity.json`) — JSON-marshalled
//     *fianu_entities.Control, i.e. the same bytes the SDK used to send via
//     the X-Fianu-Raw-Content header before the multipart switch.
//
// Returns the parsed envelope, the raw entity bytes, and the decoded
// Control. Any may be zero/nil if the request is malformed or carries only
// some of the parts; the stub treats those as silent no-ops because the
// tests that depend on captured state assert non-nil directly.
func decodeMultipartEntity(r *http.Request) (transportv1.DeployEntityFileRequest, []byte, *fianu_entities.Control) {
	var req transportv1.DeployEntityFileRequest
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return req, nil, nil
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return req, nil, nil
	}
	if vals, ok := r.MultipartForm.Value["payload"]; ok && len(vals) > 0 {
		_ = json.Unmarshal([]byte(vals[0]), &req)
	}

	fileHeaders, ok := r.MultipartForm.File["file"]
	if !ok || len(fileHeaders) == 0 {
		return req, nil, nil
	}
	fh, err := fileHeaders[0].Open()
	if err != nil {
		return req, nil, nil
	}
	defer fh.Close()
	raw, err := io.ReadAll(fh)
	if err != nil {
		return req, nil, nil
	}

	var entity fianu_entities.Control
	if err := json.Unmarshal(raw, &entity); err != nil {
		return req, raw, nil
	}
	return req, raw, &entity
}

// TestAccFianuControl_FullSpec exercises the full HCL schema introduced in
// Phase 1.1: documentation, results, relations, assets, policy_template
// (with nested measures), evaluation cases (rule + python content), and
// config. The test asserts the stub server received an entity with each
// section populated — proving the HCL → Go entity translation is faithful.
func TestAccFianuControl_FullSpec(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{Config: testAccConfigFullSpec},
			// Re-plan: identical content must produce zero diff.
			{
				Config: testAccConfigFullSpec,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})

	captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if captured == nil {
		t.Fatalf("expected the stub to have captured a deployed entity, got nil")
	}

	// Identity round-trip
	if captured.Path != "test.full.spec.checkmarx" {
		t.Errorf("entity Path = %q, want %q", captured.Path, "test.full.spec.checkmarx")
	}
	if captured.Detail.Control == nil || captured.Detail.Control.DisplayKey != "FSPEC" {
		t.Errorf("ControlInfo.DisplayKey not propagated: %+v", captured.Detail.Control)
	}

	// Documentation
	if len(captured.Detail.Documentation) != 1 || captured.Detail.Documentation[0].Title != "Vendor docs" {
		t.Errorf("Documentation not populated: %+v", captured.Detail.Documentation)
	}

	// Results: fail=true should be on the wire as the bool true.
	if v, ok := captured.Detail.Results["fail"]; !ok || v != true {
		t.Errorf("Results[fail] = %v ok=%v, want true", v, ok)
	}

	// Relations
	if len(captured.Detail.Relations) != 1 {
		t.Fatalf("expected 1 relation, got %d", len(captured.Detail.Relations))
	}
	rel := captured.Detail.Relations[0]
	if rel.Domain != "compliance.controls" || rel.Collection != "security" {
		t.Errorf("relation domain/collection wrong: %+v", rel)
	}
	if rel.Producer == nil || rel.Producer.Path != "checkmarx" {
		t.Errorf("relation producer not propagated: %+v", rel.Producer)
	}

	// Assets
	if len(captured.Detail.Assets) != 1 || string(captured.Detail.Assets[0].Type) != "module" {
		t.Errorf("Assets not propagated: %+v", captured.Detail.Assets)
	}

	// Policy template measures (nested 3 levels: vulnerabilities → critical → maximum)
	measures := captured.Detail.PolicyTemplate.Measures
	if len(measures) == 0 {
		t.Fatal("PolicyTemplate.Measures empty")
	}
	var sawMaximum bool
	for _, m := range measures {
		if m.Name != "vulnerabilities" {
			continue
		}
		for _, child := range m.Children {
			if child.Name != "critical" {
				continue
			}
			for _, leaf := range child.Children {
				if leaf.Name == "maximum" && leaf.Type == "metric" {
					sawMaximum = true
				}
			}
		}
	}
	if !sawMaximum {
		t.Errorf("expected vulnerabilities.critical.maximum measure leaf in tree: %+v", measures)
	}

	// Evaluation cases — each entry's Detail (raw bytes) must equal the content
	// the HCL passed in.
	if len(captured.Detail.Evaluation) < 2 {
		t.Fatalf("expected ≥2 evaluation cases, got %d", len(captured.Detail.Evaluation))
	}
	var ruleCase *fianu_entities.Case
	for i := range captured.Detail.Evaluation {
		if string(captured.Detail.Evaluation[i].Type) == "rule" {
			ruleCase = &captured.Detail.Evaluation[i]
			break
		}
	}
	if ruleCase == nil {
		t.Fatal("expected a 'rule' evaluation case, found none")
	}
	if !strings.Contains(string(ruleCase.Detail), "package rule") {
		t.Errorf("rule case content didn't round-trip: got %q", string(ruleCase.Detail))
	}
}

const testAccConfigFullSpec = `
provider "fianu" {}

resource "fianu_control" "full" {
  path = "test.full.spec.checkmarx"
  name = "Full Spec Test Control"
  detail = {
    full_name   = "Full Spec Acceptance Control"
    display_key = "FSPEC"
    description = "Exercises every detail section."

    documentation = [
      { title = "Vendor docs", url = "https://example.com/docs" },
    ]

    results = { fail = true }

    relations = [{
      domain     = "compliance.controls"
      collection = "security"
      path       = "checkmarx.sast"
      note       = "occurrence"
      producer   = { type = "plugin", path = "checkmarx" }
    }]

    assets = [{
      type = "module"
      series = [
        { name = "commit" },
      ]
    }]

    policy_template = {
      measures = [{
        name = "vulnerabilities"
        type = "section"
        children = [{
          name = "critical"
          type = "section"
          children = [{
            name = "maximum"
            type = "metric"
            value = "number"
          }]
        }]
      }]
    }

    evaluation = [
      { type = "rule", engine = "opa", label = "rule.rego", content = "package rule\ndefault pass = false\n" },
      { type = "detail", label = "detail.py", content = "def main(occurrence, context):\n  return {'ok': True}\n" },
    ]

    config = {
      scope = "commit"
    }
  }
}
`

// TestAccFianuControl_EvaluationContent_RoundTrips asserts that an
// evaluation case's content arrives at the server byte-for-byte. This is the
// load-bearing contract for `file()`-loaded rule.rego / detail.py.
func TestAccFianuControl_EvaluationContent_RoundTrips(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	wanted := "package rule\nimport future.keywords\n\npass if { input.ok }\n"
	cfg := fmt.Sprintf(`
provider "fianu" {}
resource "fianu_control" "rt" {
  path = "test.eval.roundtrip"
  name = "Eval Round-trip"
  detail = {
    full_name   = "Eval Round-trip"
    display_key = "ERT"
    evaluation  = [{ type = "rule", engine = "opa", content = %q }]
  }
}
`, wanted)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps:                    []resource.TestStep{{Config: cfg}},
	})

	captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if captured == nil {
		t.Fatal("no entity captured")
	}
	if len(captured.Detail.Evaluation) != 1 {
		t.Fatalf("expected 1 evaluation case, got %d", len(captured.Detail.Evaluation))
	}
	got := string(captured.Detail.Evaluation[0].Detail)
	if got != wanted {
		t.Errorf("evaluation content drifted on the wire:\nwant %q\ngot  %q", wanted, got)
	}
}

// TestAccFianuControl_ActionTriggers proves the end-to-end wiring of the
// fianu_control_test action when invoked via lifecycle.action_trigger.
//
// HCL surface under test:
//
//   - resource "fianu_control" with `lifecycle.action_trigger { events =
//     [after_create]; actions = [action.fianu_control_test.t] }`
//   - action "fianu_control_test" "t" with the matching evaluation cases
//
// On apply, terraform CLI parses the action block, invokes the action after
// the resource is created, and the action calls /entities/artifacts/test.
// The stub records that hit; the assertion proves the action fired at least
// once, which is the load-bearing claim of the auto-test feature.
//
// Requires terraform CLI ≥ 1.14 (the CLI version that introduced action
// blocks and lifecycle.action_trigger). Older binaries fail the HCL parse.
func TestAccFianuControl_ActionTriggers(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{Config: testAccConfigActionTriggers},
		},
	})

	if hits := stub.testHits.Load(); hits < 1 {
		t.Fatalf("expected /entities/artifacts/test to be called via action_trigger, got %d", hits)
	}

	captured, _ := stub.capturedTestEntity.Load().(*fianu_entities.Control)
	if captured == nil {
		t.Fatal("action invoked /entities/artifacts/test but no entity was captured by the stub")
	}
	if captured.Path != "test.action.triggers" {
		t.Errorf("test entity Path = %q, want %q", captured.Path, "test.action.triggers")
	}
	if len(captured.Detail.Evaluation) == 0 {
		t.Errorf("test entity must carry evaluation cases for the rego runner; got 0")
	}
}

const testAccConfigActionTriggers = `
provider "fianu" {}

locals {
  evaluation = [
    { type = "rule", engine = "opa", label = "rule.rego", content = "package rule\ndefault pass = false\n" },
    { type = "input", label = "occ_case_1.json", content = "{\"ok\":true}" },
  ]
}

resource "fianu_control" "trig" {
  path = "test.action.triggers"
  name = "Action Trigger Test Control"
  detail = {
    full_name   = "Action Trigger Test"
    display_key = "ATRIG"
    evaluation  = local.evaluation
  }

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.fianu_control_test.t]
    }
  }
}

action "fianu_control_test" "t" {
  config {
    path       = "test.action.triggers"
    name       = "Action Trigger Test Control"
    evaluation = local.evaluation
  }
}
`

// TestAccFianuControlTest_RejectsInvalidType proves the action's
// evaluation[].type validator catches typos at plan time. The OneOf
// validator should refuse a `type = "rulez"` entry before terraform attempts
// to apply, so users get fast feedback in their editor / CI plan step.
func TestAccFianuControlTest_RejectsInvalidType(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config:      testAccConfigInvalidEvaluationType,
				ExpectError: regexpInvalidType,
			},
		},
	})
}

// regexpInvalidType anchors specifically to terraform-plugin-framework's
// stringvalidator.OneOf failure message. Tighter than a generic "invalid
// attribute" pattern so the test catches only the bad-enum case it claims
// to test, not unrelated validation failures elsewhere in the HCL.
var regexpInvalidType = regexp.MustCompile(`(?i)value must be one of`)

const testAccConfigInvalidEvaluationType = `
provider "fianu" {}

action "fianu_control_test" "bad" {
  config {
    path = "x"
    name = "X"
    evaluation = [
      { type = "rulez", engine = "opa", content = "package rule" },
    ]
  }
}
`

// TestAccFianuControl_Import proves the composite ID round-trips through
// `terraform import`. controlModel.Detail is a value type, so ImportState has
// to seed it before the post-import Read runs — this is the flagship resource
// and the path had no coverage.
func TestAccFianuControl_Import(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{Config: testAccConfigBasicControl},
			{
				Config:            testAccConfigBasicControl,
				ResourceName:      "fianu_control.example",
				ImportState:       true,
				ImportStateId:     "control/test.control.basic",
				ImportStateVerify: true,
				// Read hydrates the envelope plus the ControlInfo trio; the
				// richer sections stay user-authored.
				ImportStateVerifyIgnore: []string{"detail"},
			},
		},
	})
}

// TestAccFianuControl_ImportRejectsWrongType pins base.ParseID's type check. A
// bare key is accepted for backward compatibility, but a wrong prefix must not
// silently import a control from another entity's key.
func TestAccFianuControl_ImportRejectsWrongType(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{Config: testAccConfigBasicControl},
			{
				Config:        testAccConfigBasicControl,
				ResourceName:  "fianu_control.example",
				ImportState:   true,
				ImportStateId: "policy/test.control.basic",
				ExpectError:   regexp.MustCompile(`invalid import id`),
			},
		},
	})
}

// TestAccFianuControl_Update covers the second-apply path on the flagship
// resource: the update reaches the server, the new values land on the wire, and
// the control keeps its uuid so destroy can still archive it.
//
// The uuid assertion is the regression guard. A skipped deploy returns an empty
// EntityID, and writing that into state makes Delete short-circuit on
// uuid == "" — after which the control is never archived.
func TestAccFianuControl_Update(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: testAccConfigBasicControl,
				Check:  resource.TestCheckResourceAttrSet("fianu_control.example", "uuid"),
			},
			{
				Config: testAccConfigUpdatedControl,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fianu_control.example", "detail.display_key", "BTC2"),
					resource.TestCheckResourceAttrSet("fianu_control.example", "uuid"),
				),
			},
			// Re-apply the same config: the "skipped" deploy, the shape that
			// used to blank the uuid across this resource family.
			{
				Config: testAccConfigUpdatedControl,
				Check:  resource.TestCheckResourceAttrSet("fianu_control.example", "uuid"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})

	captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if captured == nil {
		t.Fatal("expected the stub to have captured a deployed entity, got nil")
	}
	if captured.Detail.Control == nil || captured.Detail.Control.DisplayKey != "BTC2" {
		t.Errorf("after update, detail.control = %+v", captured.Detail.Control)
	}
	if stub.deployHits.Load() < 2 {
		t.Errorf("deploy hits = %d, want at least 2 — the update never reached the server", stub.deployHits.Load())
	}
	if got := stub.archiveHits.Load(); got == 0 {
		t.Error("archive hits = 0 — destroy could not reach the entity")
	}
}

const testAccConfigUpdatedControl = `
provider "fianu" {}

resource "fianu_control" "example" {
  path = "test.control.basic"
  name = "Basic Test Control"
  detail = {
    full_name   = "Basic Test Control"
    display_key = "BTC2"
    description = "Acceptance-test fixture, updated"
  }
}
`

// TestAccFianuControl_Form_AttachesByPath proves `detail.form` reaches the
// wire as an XEntity carrying the form's path and the form entity type. Type
// is load-bearing: XEntity.Resolve picks its resolver from that field, so an
// unset type resolves the key against the wrong table server-side.
func TestAccFianuControl_Form_AttachesByPath(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	cfg := `
provider "fianu" {}
resource "fianu_control" "formed" {
  path = "test.control.formed"
  name = "Formed Control"
  detail = {
    full_name   = "Formed Control"
    display_key = "FC"
    form        = { path = "f.form.vendor.annual_review" }
  }
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.TestCheckResourceAttr(
					"fianu_control.formed", "detail.form.path", "f.form.vendor.annual_review"),
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})

	captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if captured == nil {
		t.Fatal("no entity captured")
	}
	if captured.Detail.Form == nil {
		t.Fatal("detail.form was dropped before the wire")
	}
	if captured.Detail.Form.Path == nil || *captured.Detail.Form.Path != "f.form.vendor.annual_review" {
		t.Errorf("form path = %v, want f.form.vendor.annual_review", captured.Detail.Form.Path)
	}
	if captured.Detail.Form.Type != db_vars.EntityTypeForm {
		t.Errorf("form type = %q, want %q", captured.Detail.Form.Type, db_vars.EntityTypeForm)
	}
	if captured.Detail.Form.UUID != "" {
		t.Errorf("form uuid = %q, want empty when only path is authored", captured.Detail.Form.UUID)
	}
}

// TestAccFianuControl_Form_AttachesByUUID covers the other half of the
// exactly-one-of pair. The server accepts either key.
func TestAccFianuControl_Form_AttachesByUUID(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	const formUUID = "7c2b1f4e-9a3d-4c5b-8e1f-2a6d3b4c5d6e"
	cfg := fmt.Sprintf(`
provider "fianu" {}
resource "fianu_control" "formed" {
  path = "test.control.formed.uuid"
  name = "Formed Control"
  detail = {
    full_name   = "Formed Control"
    display_key = "FC"
    form        = { uuid = %q }
  }
}
`, formUUID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps:                    []resource.TestStep{{Config: cfg}},
	})

	captured, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
	if captured == nil || captured.Detail.Form == nil {
		t.Fatal("detail.form was dropped before the wire")
	}
	if captured.Detail.Form.UUID != formUUID {
		t.Errorf("form uuid = %q, want %q", captured.Detail.Form.UUID, formUUID)
	}
	if captured.Detail.Form.Path != nil {
		t.Errorf("form path = %v, want nil when only uuid is authored", *captured.Detail.Form.Path)
	}
}

// TestAccFianuControl_Form_RejectsBothKeys and its sibling below pin the
// exactly-one-of contract at plan time. Server-side the check is
// "path or uuid is required" (pkg/controls/db.go), which would otherwise
// surface as an apply-time deploy failure.
func TestAccFianuControl_Form_RejectsBothKeys(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{{
			Config: `
provider "fianu" {}
resource "fianu_control" "formed" {
  path = "test.control.formed.both"
  name = "Formed Control"
  detail = {
    full_name   = "Formed Control"
    display_key = "FC"
    form        = { path = "f.form.x", uuid = "7c2b1f4e-9a3d-4c5b-8e1f-2a6d3b4c5d6e" }
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
		}},
	})
}

func TestAccFianuControl_Form_RejectsNeitherKey(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{{
			Config: `
provider "fianu" {}
resource "fianu_control" "formed" {
  path = "test.control.formed.neither"
  name = "Formed Control"
  detail = {
    full_name   = "Formed Control"
    display_key = "FC"
    form        = {}
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
		}},
	})
}

// TestAccFianuControl_Approvals proves `detail.approvals` reaches the wire in
// the server's shape, and the three states Terraform can express: rules
// (replace), `rules = []` (clear), and unset (nil on the wire, so the server
// keeps whatever the Console set).
func TestAccFianuControl_Approvals(t *testing.T) {
	stub := newConsoleStub(t)
	defer stub.server.Close()

	t.Setenv("TF_ACC", "1")
	t.Setenv("FIANU_HOST", stub.server.URL)
	t.Setenv("FIANU_TOKEN", "test-bearer")

	deployed := func(check func(*fianu_entities.Approvals) error) resource.TestCheckFunc {
		return func(*terraform.State) error {
			c, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
			if c == nil {
				return fmt.Errorf("no deployed entity captured")
			}
			return check(c.Detail.Approvals)
		}
	}
	want := &fianu_entities.Approvals{Rules: []fianu_entities.ApprovalRule{{
		ID: "first-cve-per-asset", Enabled: true,
		SubjectTypes: []fianu_entities.ApprovalSubjectType{fianu_entities.ApprovalSubjectException},
		History: &fianu_entities.ApprovalHistory{Measure: "vulnerabilities.cves",
			Scope: fianu_entities.ApprovalHistoryScopeAsset, MaxAssets: 25},
		Criteria: &fianu_entities.ApprovalCriteria{Expressions: []fianu_entities.ApprovalExpression{
			{ExprSource: "$history.occurrence == 1"}}},
		Action: fianu_entities.ApprovalAction{Type: fianu_entities.ApprovalActionAutoApprove},
	}, {
		ID: "second-alert-owner", Name: "Second exception needs the control owner", Enabled: true,
		SubjectTypes: []fianu_entities.ApprovalSubjectType{fianu_entities.ApprovalSubjectException},
		History:      &fianu_entities.ApprovalHistory{Measure: "vulnerabilities.alerts", Key: "alert_id"},
		Criteria: &fianu_entities.ApprovalCriteria{Expressions: []fianu_entities.ApprovalExpression{
			{ExprSource: "$history.occurrence == 2"}}},
		Action: fianu_entities.ApprovalAction{Type: fianu_entities.ApprovalActionRequire, Distinct: true,
			Requirements: []fianu_entities.ApprovalRequirement{{Label: "Control Owner", Approvers: []string{"role:owner@control"}, Count: 1}}},
	}}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAccConfigControlApprovals, testAccApprovalsRule),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("fianu_control.example", "detail.approvals.rules.0.enabled", "true"),
					deployed(func(got *fianu_entities.Approvals) error {
						if !reflect.DeepEqual(got, want) {
							return fmt.Errorf("deployed approvals = %+v, want %+v", got, want)
						}
						return nil
					}),
					func(*terraform.State) error {
						c, _ := stub.capturedEntity.Load().(*fianu_entities.Control)
						got := c.Detail.PolicyTemplate.Measures[0].Children[1].Keys
						wantKeys := []fianu_entities.MeasureKey{{Name: "alert_id", Type: fianu_entities.MeasureKeyTypeString}}
						if !reflect.DeepEqual(got, wantKeys) {
							return fmt.Errorf("alerts keys = %+v, want %+v", got, wantKeys)
						}
						return nil
					},
				),
			},
			{
				Config: fmt.Sprintf(testAccConfigControlApprovals, testAccApprovalsRule),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: fmt.Sprintf(testAccConfigControlApprovals, "approvals = { rules = [] }"),
				Check: deployed(func(got *fianu_entities.Approvals) error {
					if got == nil || len(got.Rules) != 0 {
						return fmt.Errorf("rules = [] must deploy an empty block that clears the rules, got %+v", got)
					}
					return nil
				}),
			},
			{
				Config: fmt.Sprintf(testAccConfigControlApprovals, ""),
				Check: deployed(func(got *fianu_entities.Approvals) error {
					if got != nil {
						return fmt.Errorf("unset approvals must deploy no block so the server keeps its rules, got %+v", got)
					}
					return nil
				}),
			},
		},
	})
}

// testAccApprovalsRule declares the measures its history rules read: the
// server rejects a per-asset rule whose measure the control does not declare.
const testAccApprovalsRule = `policy_template = {
      measures = [{
        name = "vulnerabilities"
        type = "section"
        children = [
          { name = "cves", type = "metric", value = "array.string" },
          { name = "alerts", type = "metric", value = "array.object", keys = [{ name = "alert_id", type = "string" }] },
        ]
      }]
    }
    approvals = {
      rules = [{
        id            = "first-cve-per-asset"
        subject_types = ["exception"]
        history       = { measure = "vulnerabilities.cves", scope = "asset", max_assets = 25 }
        criteria      = { expressions = ["$history.occurrence == 1"] }
        action        = { type = "auto_approve" }
      }, {
        id            = "second-alert-owner"
        name          = "Second exception needs the control owner"
        subject_types = ["exception"]
        history       = { measure = "vulnerabilities.alerts", key = "alert_id" }
        criteria      = { expressions = ["$history.occurrence == 2"] }
        action = {
          type         = "require"
          distinct     = true
          requirements = [{ label = "Control Owner", approvers = ["role:owner@control"], count = 1 }]
        }
      }]
    }`

const testAccConfigControlApprovals = `
provider "fianu" {}

resource "fianu_control" "example" {
  path = "test.control.basic"
  name = "Basic Test Control"
  detail = {
    full_name   = "Basic Test Control"
    display_key = "BTC"
    %s
  }
}
`

// TestAccFianuControl_Approvals_RejectsUnknownAction proves enum typos fail at
// plan time, including a combine_with typo that core would read as AND.
func TestAccFianuControl_Approvals_RejectsUnknownAction(t *testing.T) {
	t.Setenv("TF_ACC", "1")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(testAccConfigControlApprovals,
				`approvals = { rules = [{ id = "a", action = { type = "maybe" } }] }`),
			ExpectError: regexp.MustCompile(`value must be one of`),
		}, {
			Config: fmt.Sprintf(testAccConfigControlApprovals,
				`approvals = { rules = [{ id = "a", history = { scope = "repo" }, action = { type = "auto_approve" } }] }`),
			ExpectError: regexp.MustCompile(`value must be one of`),
		}, {
			Config: fmt.Sprintf(testAccConfigControlApprovals,
				`approvals = { rules = [{ id = "a", criteria = { combine_with = "ANY", expressions = ["true"] }, action = { type = "auto_approve" } }] }`),
			ExpectError: regexp.MustCompile(`combine_with value must be\s+one\s+of`),
		}},
	})
}
