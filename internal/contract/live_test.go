// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Package contract holds live tests that run the provider against a real
// Fianu server. They skip unless FIANU_CONTRACT=1.
package contract

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	sdk "github.com/fianulabs/core/v2/external/pkg/sdk/v2"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fianulabs/terraform-provider-fianu/internal/provider"
)

var liveEnv = []string{"FIANU_HOST", "FIANU_CLIENT_ID", "FIANU_CLIENT_SECRET", "FIANU_TOKEN_URL"}

// liveFactories skips unless FIANU_CONTRACT=1 and fails when any credential
// is missing. The provider reads the FIANU_* variables itself, so test HCL
// carries an empty provider block.
func liveFactories(t *testing.T) map[string]func() (tfprotov6.ProviderServer, error) {
	t.Helper()
	if os.Getenv("FIANU_CONTRACT") != "1" {
		t.Skip("FIANU_CONTRACT is not 1; live contract tests skipped")
	}
	for _, k := range liveEnv {
		if os.Getenv(k) == "" {
			t.Fatalf("FIANU_CONTRACT=1 but %s is unset", k)
		}
	}
	// FIANU_TOKEN outranks OIDC in the provider; clear it so the test proves the client-credentials path.
	t.Setenv("FIANU_TOKEN", "")
	return map[string]func() (tfprotov6.ProviderServer, error){
		"fianu": providerserver.NewProtocol6WithError(provider.New("contract")()),
	}
}

// prefix namespaces every path a run creates so parallel runs never collide.
func prefix(t *testing.T) string {
	t.Helper()
	id := os.Getenv("GITHUB_RUN_ID")
	if id == "" {
		id = strconv.FormatInt(time.Now().Unix(), 10)
	}
	return "tfc." + id + "."
}

// liveClient builds an SDK client from the same environment the provider
// reads, for checks that must see the server, not Terraform state.
func liveClient(t *testing.T) *sdk.Client {
	t.Helper()
	audience := os.Getenv("FIANU_AUDIENCE")
	if audience == "" {
		audience = "https://fianu.us.auth0.com/api/v2" // keep in step with provider.defaultAudience
	}
	c, err := sdk.NewClient(
		sdk.WithBaseURL(os.Getenv("FIANU_HOST")),
		sdk.WithOIDC(os.Getenv("FIANU_CLIENT_ID"), os.Getenv("FIANU_CLIENT_SECRET"), os.Getenv("FIANU_TOKEN_URL")),
		sdk.WithOIDCAudience(audience),
	)
	if err != nil {
		t.Fatalf("build sdk client: %v", err)
	}
	return c
}

// TestLive_Auth proves the OIDC credentials reach the server: a read of a
// missing control must come back as a 404, not an auth failure.
func TestLive_Auth(t *testing.T) {
	factories := liveFactories(t)
	path := prefix(t) + "missing"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "fianu" {}
data "fianu_control" "missing" {
  path = %q
}
`, path),
			ExpectError: regexp.MustCompile(regexp.QuoteMeta(fmt.Sprintf("control %q not found", path))),
		}},
	})
}

const incidentExpression = "$application.properties.application_exposure.(list_string).exists(v, v in ['Internet-Facing'])"

func indexConfig(path, description, expression string) string {
	desc := ""
	if description != "" {
		desc = fmt.Sprintf("description = %q", description)
	}
	return fmt.Sprintf(`
provider "fianu" {}
resource "fianu_index" "live" {
  path = %q
  name = "Contract Index"
  detail = {
    %s
    asset_type            = "repository"
    dependent_asset_types = ["application"]
    expressions = [
      { source = %q },
    ]
  }
}
`, path, desc, expression)
}

// TestLive_Index runs the index lifecycle against the server: the incident
// expression is accepted verbatim, a re-plan is empty, removing description
// clears it on the server, and a broken expression fails with F_40001. An
// index saves through UpdateIndex, not base.Deploy, so this does not cover D6.
func TestLive_Index(t *testing.T) {
	factories := liveFactories(t)
	client := liveClient(t)
	path := prefix(t) + "index"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: indexConfig(path, "contract test index", incidentExpression)},
			{
				Config: indexConfig(path, "contract test index", incidentExpression),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: indexConfig(path, "", incidentExpression),
				// State never hydrates detail.description, so only a server fetch proves the field was cleared.
				Check: func(*terraform.State) error {
					got, err := client.GetIndex(context.Background(), path, nil, nil, nil)
					if err != nil {
						return fmt.Errorf("fetch index %q: %w", path, err)
					}
					if got.Detail.Description != "" {
						return fmt.Errorf("server kept description %q after it was removed from config", got.Detail.Description)
					}
					return nil
				},
			},
			{
				Config:      indexConfig(path, "", "$application.properties.(("),
				ExpectError: regexp.MustCompile(`F_40001`),
			},
		},
	})
}
