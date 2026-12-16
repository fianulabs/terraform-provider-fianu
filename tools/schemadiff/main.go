// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Command schemadiff classifies the change between two schema dumps.
//
//	go run ./tools/schemadiff OLD NEW
//
// It prints patch, minor, or breaking on stdout and one reason per line on
// stderr. It exits 0 for every class, and 2 when a dump cannot be read.
package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/fianulabs/terraform-provider-fianu/internal/schemadump"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: schemadiff OLD NEW")
		os.Exit(2)
	}
	oldDump, err := read(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "schemadiff:", err)
		os.Exit(2)
	}
	newDump, err := read(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "schemadiff:", err)
		os.Exit(2)
	}
	class, reasons := schemadump.Classify(oldDump, newDump)
	for _, r := range reasons {
		fmt.Fprintln(os.Stderr, r)
	}
	fmt.Println(class)
}

func read(path string) (schemadump.Dump, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return schemadump.Dump{}, err
	}
	d, err := schemadump.Read(bytes.NewReader(b))
	if err != nil {
		return schemadump.Dump{}, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}
