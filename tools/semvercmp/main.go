// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Command semvercmp compares two Go module versions, ordering pseudo-versions
// correctly.
//
//	go run ./tools/semvercmp A B
//
// It prints -1, 0, or 1, and exits 2 when either version is invalid.
package main

import (
	"fmt"
	"os"

	"golang.org/x/mod/semver"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: semvercmp A B")
		os.Exit(2)
	}
	c, err := compare(os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "semvercmp:", err)
		os.Exit(2)
	}
	fmt.Println(c)
}

func compare(a, b string) (int, error) {
	for _, v := range []string{a, b} {
		if !semver.IsValid(v) {
			return 0, fmt.Errorf("invalid version %q", v)
		}
	}
	return semver.Compare(a, b), nil
}
