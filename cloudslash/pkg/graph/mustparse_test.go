// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package graph

import "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"

// MustParse parses a CRN string for tests, returning a synthetic CRN when the
// input predates the strict CRN format (e.g. the legacy "arn:*" fixtures).
func MustParse(raw string) crn.CRN {
	c, err := crn.Parse(raw)
	if err != nil {
		return crn.CRN{Provider: "test", Service: "mock", Type: "resource", ID: raw}
	}
	return c
}
