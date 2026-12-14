// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package coverage

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	fianu_entities "github.com/fianulabs/core/v2/external/db/types/fianu/entities"

	"github.com/fianulabs/terraform-provider-fianu/internal/schemadump"
)

type sampleChild struct {
	Child string `json:"child"`
}

type sampleEmbedded struct {
	Flat string `json:"flat"`
}

type sample struct {
	sampleEmbedded
	Skipped  string          `json:"-"`
	Optional string          `json:"optional,omitempty"`
	Raw      json.RawMessage `json:"raw"`
	Any      map[string]any  `json:"any"`
	Items    []sampleChild   `json:"items"`
	When     time.Time       `json:"when"`
	ByName   map[string]sampleChild
}

func TestCoreKeys(t *testing.T) {
	got := CoreKeys(reflect.TypeFor[sample]())
	want := []string{"ByName.child", "any", "flat", "items.child", "optional", "raw", "when"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CoreKeys(sample) = %v, want %v", got, want)
	}

	type env = fianu_entities.StandardEntity[sampleChild]
	keys := CoreKeys(reflect.TypeFor[env]())
	has := map[string]bool{}
	for _, k := range keys {
		has[k] = true
	}
	for _, k := range []string{"_envelope.uuid", "_envelope.version.uuid", "detail.child"} {
		if !has[k] {
			t.Errorf("CoreKeys(StandardEntity) lacks %s; got %v", k, keys)
		}
	}
	for _, k := range keys {
		if !strings.HasPrefix(k, "_envelope.") && !strings.HasPrefix(k, "detail.") {
			t.Errorf("CoreKeys(StandardEntity) key %s is neither envelope nor detail", k)
		}
	}
}

func TestMissing(t *testing.T) {
	const res = "fianu_index"
	keys := Keys(res)
	envKeys := Keys(Envelope)
	if len(keys) < 2 || len(envKeys) == 0 {
		t.Fatalf("too few keys: %v / %v", keys, envKeys)
	}
	d := schemadump.Dump{Resources: map[string]schemadump.Schema{}}
	for r := range Types {
		d.Resources[r] = schemadump.Schema{"name": {}}
	}
	full := func() File {
		f := File{Envelope: {}}
		for _, k := range envKeys {
			f[Envelope][k] = "omit:test"
		}
		for r := range Types {
			f[r] = map[string]string{}
			for _, k := range Keys(r) {
				f[r][k] = "omit:test"
			}
		}
		f[res][keys[1]] = "tf:name"
		return f
	}
	if got := Missing(full(), d); len(got) != 0 {
		t.Fatalf("complete file: %v", got)
	}

	cases := map[string]struct {
		edit func(File)
		want string
	}{
		"no entry":   {func(f File) { delete(f[res], keys[0]) }, res + " " + keys[0] + ": no entry"},
		"stale":      {func(f File) { f[res]["gone"] = "omit:x" }, res + " gone: stale entry"},
		"empty omit": {func(f File) { f[res][keys[0]] = "omit: " }, res + " " + keys[0] + ": omit needs a reason"},
		"todo":       {func(f File) { f[res][keys[0]] = "omit:TODO" }, res + " " + keys[0] + ": omit:TODO"},
		"bad tf":     {func(f File) { f[res][keys[0]] = "tf:nope" }, res + " " + keys[0] + ": tf:nope not in schema"},
		"env bad tf": {func(f File) { f[Envelope][envKeys[0]] = "tf:nope" }, Envelope + " " + envKeys[0] + ": tf:nope not in schema"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := full()
			c.edit(f)
			got := Missing(f, d)
			if len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
				t.Errorf("Missing = %q, want one line starting %q", got, c.want)
			}
		})
	}
}

func TestCoverage(t *testing.T) {
	var f File
	b, err := os.ReadFile("../../schema/coverage.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	df, err := os.Open("../../schema/provider.json")
	if err != nil {
		t.Fatal(err)
	}
	defer df.Close()
	d, err := schemadump.Read(df)
	if err != nil {
		t.Fatal(err)
	}
	if got := Missing(f, d); len(got) > 0 {
		t.Errorf("schema/coverage.json is out of step with core; expose each key or add omit:<reason>. Run go run ./tools/coverage -init <resource> to add entries.\n%s", strings.Join(got, "\n"))
	}
}
