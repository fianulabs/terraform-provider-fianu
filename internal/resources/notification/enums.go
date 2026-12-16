// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package notification

import (
	"slices"
	"strings"

	db_vars "github.com/fianulabs/core/v2/external/db/variables"
	pkgvars "github.com/fianulabs/core/v2/external/pkg/variables"
)

// strs converts one of core's typed enum lists for stringvalidator.OneOf,
// sorted so the generated docs stay stable.
func strs[T ~string](vals []T) []string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	slices.Sort(out)
	return out
}

func podTypeDocList() string   { return backtickList(strs(db_vars.NotificationPodTypes())) }
func recipientDocList() string { return backtickList(strs(pkgvars.Recipients())) }
func channelDocList() string   { return backtickList(strs(pkgvars.Channels())) }

func backtickList(vals []string) string {
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = "`" + v + "`"
	}
	return strings.Join(quoted, ", ")
}
