// Copyright (c) Fianu Labs, Inc. and contributors
// SPDX-License-Identifier: MPL-2.0

package main

import "testing"

func TestCompare(t *testing.T) {
	tests := []struct {
		a, b    string
		want    int
		wantErr bool
	}{
		{"v2.26.9", "v2.26.9-0.20261201000000-abcdef123456", 1, false},
		{"v2.26.8", "v2.26.31", -1, false},
		{"v2.26.8", "v2.26.8", 0, false},
		{"latest", "v2.26.8", 0, true}, // main exits 2 on this error
	}
	for _, tt := range tests {
		got, err := compare(tt.a, tt.b)
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("compare(%s, %s) = %d, %v; want %d, error %v", tt.a, tt.b, got, err, tt.want, tt.wantErr)
		}
	}
}
