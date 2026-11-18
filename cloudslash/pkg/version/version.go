// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package version

import "strings"

// Current is the application version, injected at build time.
var Current = "dev"

// BuildMetadata constants.
const AppName = "CloudSlash"
const ReleaseName = "horizon"
const License = "AGPLv3 (Enterprise)"
const VersionURL = "https://raw.githubusercontent.com/wearedevilabs/CloudSlash-Core/main/VERSION"

// Formatted returns the human-friendly display string: "cloudslash horizon 2.3.0".
func Formatted() string {
	v := strings.TrimPrefix(Current, "v")
	v = strings.TrimPrefix(v, "horizon-")
	if v == "" || v == "dev" {
		v = "2.3.0"
	}
	return "cloudslash horizon " + v
}
