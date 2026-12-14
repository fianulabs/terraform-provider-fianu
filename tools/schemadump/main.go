// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Command schemadump writes the provider's flattened schema as JSON.
//
//	go run ./tools/schemadump -o schema/provider.json
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/fianulabs/terraform-provider-fianu/internal/provider"
	"github.com/fianulabs/terraform-provider-fianu/internal/schemadump"
)

func main() {
	out := flag.String("o", "", "output file (default stdout)")
	flag.Parse()

	d, err := schemadump.Build(context.Background(), provider.New("dev")())
	if err != nil {
		fmt.Fprintln(os.Stderr, "schemadump:", err)
		os.Exit(1)
	}
	var buf bytes.Buffer
	if err := schemadump.Write(&buf, d); err != nil {
		fmt.Fprintln(os.Stderr, "schemadump:", err)
		os.Exit(1)
	}
	if *out == "" {
		_, err = os.Stdout.Write(buf.Bytes())
	} else {
		err = os.WriteFile(*out, buf.Bytes(), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "schemadump:", err)
		os.Exit(1)
	}
}
