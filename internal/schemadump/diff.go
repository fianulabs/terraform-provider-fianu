// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package schemadump

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

type Class string

const (
	Patch    Class = "patch"
	Minor    Class = "minor"
	Breaking Class = "breaking"
)

var rank = map[Class]int{Patch: 0, Minor: 1, Breaking: 2}

// Classify returns the highest class of change between two dumps, and one
// reason per change. Tightening a schema is breaking; relaxing it is minor.
func Classify(oldDump, newDump Dump) (Class, []string) {
	c := &classifier{class: Patch}
	c.schema("provider", oldDump.Provider, newDump.Provider)
	c.group("resource", oldDump.Resources, newDump.Resources)
	c.group("data source", oldDump.DataSources, newDump.DataSources)
	c.group("action", oldDump.Actions, newDump.Actions)
	return c.class, c.reasons
}

type classifier struct {
	class   Class
	reasons []string
}

func (c *classifier) add(cl Class, format string, args ...any) {
	if rank[cl] > rank[c.class] {
		c.class = cl
	}
	c.reasons = append(c.reasons, string(cl)+": "+fmt.Sprintf(format, args...))
}

func (c *classifier) group(kind string, o, n map[string]Schema) {
	for _, name := range union(o, n) {
		os, inOld := o[name]
		ns, inNew := n[name]
		switch {
		case !inOld:
			c.add(Minor, "%s %s added", kind, name)
		case !inNew:
			c.add(Breaking, "%s %s removed", kind, name)
		default:
			c.schema(kind+" "+name, os, ns)
		}
	}
}

func (c *classifier) schema(where string, o, n Schema) {
	for _, path := range union(o, n) {
		oa, inOld := o[path]
		na, inNew := n[path]
		parent, nested := parentOf(path)
		switch {
		case !inOld:
			// A required child of a new optional parent does not break existing config.
			_, parentExisted := o[parent]
			if na.Required && (!nested || parentExisted) {
				c.add(Breaking, "%s: %s added as required", where, path)
			} else {
				c.add(Minor, "%s: %s added", where, path)
			}
		case !inNew:
			if _, parentStays := n[parent]; nested && !parentStays {
				continue // the parent's removal already says it
			}
			c.add(Breaking, "%s: %s removed", where, path)
		default:
			c.attr(where+": "+path, oa, na)
		}
	}
}

func (c *classifier) attr(where string, o, n Attr) {
	before := len(c.reasons)

	if ot, nt := compact(o.Type), compact(n.Type); ot != nt {
		c.add(Breaking, "%s type changed from %s to %s", where, ot, nt)
	}
	switch {
	case !o.Required && n.Required:
		c.add(Breaking, "%s became required", where)
	case o.Required && !n.Required:
		c.add(Minor, "%s is no longer required", where)
	}
	if (o.Required || o.Optional) && !n.Required && !n.Optional {
		c.add(Breaking, "%s can no longer be set", where)
	}
	switch {
	case !o.RequiresReplace && n.RequiresReplace:
		c.add(Breaking, "%s now forces replacement", where)
	case o.RequiresReplace && !n.RequiresReplace:
		c.add(Minor, "%s no longer forces replacement", where)
	}

	switch {
	case len(o.Enum) > 0 && len(n.Enum) == 0:
		c.add(Minor, "%s enum constraint removed", where)
	case len(o.Enum) == 0 && len(n.Enum) > 0:
		c.add(Breaking, "%s enum constraint added %q", where, n.Enum)
	default:
		if gone := minus(o.Enum, n.Enum); len(gone) > 0 {
			c.add(Breaking, "%s enum values removed %q", where, gone)
		}
		if added := minus(n.Enum, o.Enum); len(added) > 0 {
			c.add(Minor, "%s enum values added %q", where, added)
		}
	}

	if o.CustomType != n.CustomType {
		c.add(Breaking, "%s custom type changed from %q to %q", where, o.CustomType, n.CustomType)
	}
	if o.Default != n.Default {
		c.add(Breaking, "%s default changed from %q to %q", where, o.Default, n.Default)
	}
	for _, v := range minus(n.Validators, o.Validators) {
		c.add(Breaking, "%s validator added %q", where, v)
	}
	for _, v := range minus(o.Validators, n.Validators) {
		c.add(Minor, "%s validator removed %q", where, v)
	}
	if !o.Deprecated && n.Deprecated {
		c.add(Minor, "%s deprecated", where)
	}

	// Anything else (computed, sensitive, an undeprecation) changes the
	// schema users see without tightening it.
	if len(c.reasons) == before {
		o.Type, n.Type = nil, nil
		if !reflect.DeepEqual(o, n) {
			c.add(Minor, "%s flags changed", where)
		}
	}
}

func union[V any](a, b map[string]V) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func parentOf(path string) (string, bool) {
	i := strings.LastIndex(path, ".")
	if i < 0 {
		return "", false
	}
	return path[:i], true
}

// minus returns the values of a missing from b, counting duplicates.
func minus(a, b []string) []string {
	left := map[string]int{}
	for _, s := range b {
		left[s]++
	}
	var out []string
	for _, s := range a {
		if left[s] > 0 {
			left[s]--
			continue
		}
		out = append(out, s)
	}
	return out
}

func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}
