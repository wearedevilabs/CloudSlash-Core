// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package config

import "os"

// HorizonAPIURL returns the base URL for the CloudSlash Horizon SaaS API.
// It can be overridden with CLOUDSLASH_API_URL (used by `cs sync` and
// `cs remediate`), defaulting to the production endpoint.
func HorizonAPIURL() string {
	if v := os.Getenv("CLOUDSLASH_API_URL"); v != "" {
		return v
	}
	return "https://api.cloudslash.dev"
}

// HorizonAppURL returns the base URL for the CloudSlash Horizon web dashboard.
// It can be overridden with CLOUDSLASH_APP_URL, defaulting to production.
func HorizonAppURL() string {
	if v := os.Getenv("CLOUDSLASH_APP_URL"); v != "" {
		return v
	}
	return "https://app.cloudslash.dev"
}
