// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

// Command coverage adds schema/coverage.json entries for one resource's core
// keys. A key whose snake_case path is an attribute gets tf:<path>; any other
// key gets omit:TODO, for a maintainer to replace with a reason. Existing
// entries are kept.
//
//	go run ./tools/coverage -init fianu_index
//	go run ./tools/coverage -init _envelope
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/fianulabs/terraform-provider-fianu/internal/coverage"
	"github.com/fianulabs/terraform-provider-fianu/internal/schemadump"
)

func main() {
	res := flag.String("init", "", "resource to add entries for, or _envelope")
	file := flag.String("coverage", "schema/coverage.json", "coverage file")
	dump := flag.String("dump", "schema/provider.json", "schema dump")
	flag.Parse()
	if err := run(*res, *file, *dump); err != nil {
		fmt.Fprintln(os.Stderr, "coverage:", err)
		os.Exit(1)
	}
}

func run(res, file, dump string) error {
	keys := coverage.Keys(res)
	if len(keys) == 0 {
		return fmt.Errorf("-init %q: not in coverage.Types", res)
	}
	b, err := os.ReadFile(dump)
	if err != nil {
		return err
	}
	d, err := schemadump.Read(bytes.NewReader(b))
	if err != nil {
		return err
	}

	f := coverage.File{}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if f[res] == nil {
		f[res] = map[string]string{}
	}
	for _, k := range keys {
		if _, ok := f[res][k]; ok {
			continue
		}
		f[res][k] = "omit:TODO"
		if p := snake(k); inAll(p, coverage.Schemas(res, d)) {
			f[res][k] = "tf:" + p
		}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(f); err != nil {
		return err
	}
	return os.WriteFile(file, buf.Bytes(), 0o644)
}

func inAll(attr string, schemas map[string]schemadump.Schema) bool {
	for _, s := range schemas {
		if _, ok := s[attr]; !ok {
			return false
		}
	}
	return true
}

// snake converts each segment of a dotted camelCase path, "assetTypePath" → "asset_type_path".
func snake(path string) string {
	var b strings.Builder
	rs := []rune(path)
	for i, r := range rs {
		if unicode.IsUpper(r) {
			// Break before an upper rune that starts a word: after a lower
			// rune, or before a lower rune inside an acronym ("URLPath").
			if i > 0 && rs[i-1] != '.' && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]) ||
				i+1 < len(rs) && unicode.IsLower(rs[i+1]) && unicode.IsUpper(rs[i-1])) {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}
