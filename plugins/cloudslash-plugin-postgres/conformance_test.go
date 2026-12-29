// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package main

import (
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/plugintest"
)

// TestPluginConformance runs the SDK conformance kit. The scan and preflight
// probes are skipped because they need live cloud access.
func TestPluginConformance(t *testing.T) {
	plugintest.Run(t, &PostgresProvider{}, plugintest.Options{SkipPreflight: true})
}
