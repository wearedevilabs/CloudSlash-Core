// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package version

import "testing"

func TestConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"app name", AppName, "CloudSlash"},
		{"license", License, "AGPLv3 (Enterprise)"},
		{
			"version url",
			VersionURL,
			"https://raw.githubusercontent.com/wearedevilabs/CloudSlash-Core/main/VERSION",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestCurrentDefaultIsDev(t *testing.T) {
	// Current is set at build time via -ldflags; the checked-in default is "dev".
	if Current != "dev" {
		t.Errorf("Current default = %q, want %q", Current, "dev")
	}
}
