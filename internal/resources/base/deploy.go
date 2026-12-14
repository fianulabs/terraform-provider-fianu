// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package base

import (
	"context"
	"encoding/json"
	"fmt"

	fianu_types "github.com/fianulabs/core/v2/external/db/types/fianu"
	db_vars "github.com/fianulabs/core/v2/external/db/variables"
	sdk "github.com/fianulabs/core/v2/external/pkg/sdk/v2"
	transportv1 "github.com/fianulabs/core/v2/external/transport/http/v1"
)

// Deploy marshals entity and posts it to /api/entities/artifacts/deploy.
// It always sends DeploymentModeOverwrite: the default mode applies a partial
// update, so an attribute removed from HCL would stay on the server.
func Deploy(ctx context.Context, c *sdk.Client, t db_vars.EntityType, path string, entity any, dryRun bool) (*transportv1.DeployEntityFileResponse, error) {
	body, err := json.Marshal(entity)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", t, err)
	}
	entityType := string(t)
	return c.DeployEntityFile(ctx, transportv1.DeployEntityFileRequest{
		General:        fianu_types.General{EntityType: &entityType, Path: &path},
		DeploymentMode: transportv1.DeploymentModeOverwrite,
	}, body, dryRun)
}
