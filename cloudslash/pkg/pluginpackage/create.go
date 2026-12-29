// SPDX-License-Identifier: AGPL-3.0-or-later
package pluginpackage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
)

// CreatePolicy creates an independently published, data-only example. The
// synthetic fixtures never become installed resources or production findings.
func CreatePolicy(ctx context.Context, dir, name, repository string) error {
	if repository == "" {
		return errors.New("repository is required to create a portable package")
	}
	files, err := policyFiles(name, repository)
	if err != nil {
		return err
	}
	return writeNewDirectory(ctx, dir, files)
}

func policyFiles(name, repository string) (map[string][]byte, error) {
	if !manifest.ValidPackageName(name) {
		return nil, errors.New("invalid package name")
	}
	ref, err := registry.ParseRef("github:" + repository)
	if repository != "" && (err != nil || ref == nil || !ref.GitHub || ref.GitRef != "") {
		return nil, errors.New("repository must be GitHub owner/repository without a version")
	}
	profile := core.Profile{ID: "review", Version: "0.1.0", Rules: []core.Rule{{ID: "review-required", Version: "1", Source: "example-source", Property: "review_required", Equals: json.RawMessage(`true`), Category: "review", Severity: "info", Title: "Review the source observation", RequiresEvidence: true}}}
	profileBytes, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return nil, err
	}
	profileBytes = append(profileBytes, '\n')
	m := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Name: name, Version: "0.1.0", Type: "policy-pack", Description: "Informational policy package; replace example rules before publishing", Source: "github:" + repository,
		PolicyProfiles: []manifest.PolicyProfile{{ID: profile.ID, Version: profile.Version, Schema: manifest.InformationalProfileSchema, URL: fmt.Sprintf("https://github.com/%s/releases/download/v0.1.0/review.json", repository), SHA256: checksum(profileBytes)}}}
	if repository == "" {
		m.Source = ""
		m.PolicyProfiles[0].URL = ""
	}
	if err := m.Validate(); repository != "" && err != nil {
		return nil, err
	}
	makeCase := func(name string, value bool) Case {
		properties, _ := json.Marshal(map[string]bool{"review_required": value})
		id := "crn:devi:example-source:lab:observations:item::sample"
		want := []string{}
		if value {
			want = append(want, id)
		}
		return Case{Name: name, PolicyID: "review", WantCRNs: want, Input: core.Envelope{State: core.Complete,
			Provenance: core.Provenance{PluginID: "example-source", PluginVersion: "1.0.0", Capability: "read"},
			Resources:  []core.Resource{{CRN: id, Properties: properties, Evidence: []string{"synthetic-observation"}}},
			Evidence:   []core.Evidence{{ID: "synthetic-observation", Source: "fixture:synthetic", Observation: properties}}}}
	}
	suite := Suite{SchemaVersion: 1, Cases: []Case{makeCase("matching observation", true), makeCase("nonmatching observation", false)}}
	missingEvidence := makeCase("missing evidence", true)
	missingEvidence.Input.Resources[0].Evidence = nil
	missingEvidence.WantCRNs = []string{}
	suite.Cases = append(suite.Cases, missingEvidence)
	suiteBytes, _ := json.MarshalIndent(suite, "", "  ")
	manifestBytes, _ := json.MarshalIndent(m, "", "  ")
	readme := `# Community policy package

This is an independently installed policy package, not part of CloudSlash core.
It needs no Go toolchain and executes no publisher code.

Replace the example-source rule in policies/review.json with your domain rules.
Keep measurements, units, observation windows, and evidence requirements explicit.
The synthetic cases in tests/policies.json are test data, never live resources.
Add matching, nonmatching, missing-evidence, and boundary cases for every profile.

## Build and verify

From this directory, after editing the rules and fixtures:

    cloudslash plugin build

This validates the manifest and rules, refreshes hashes, runs every fixture, and
packages the release into dist/<name>-<content-digest>. Run it again after edits.
Unchanged builds reuse verified output. Changed builds get a new directory.
Source files and previous releases are never overwritten.

To include signing in the same build, set CLOUDSLASH_PLUGIN_SIGNING_KEY_FILE
once in your shell/CI environment or pass --key-file /private/path/publisher.pem.
Use an Ed25519 PKCS#8 PRIVATE KEY PEM file with permissions 0600 or stricter.
Keep it outside the project and release, and never commit it. Distribute the
raw 32-byte public key as base64 through a trusted channel; consumers configure
CLOUDSLASH_REGISTRY_PUBLIC_KEY before installing.

You do not need separate lint, test, pack, or sign steps for a normal build.
Those commands remain available for focused debugging and existing automation.
Do not reuse a published version for changed content.

## Publish independently

Choose the package/profile versions and release URLs in plugin.json first.
Use the signed release when signing, otherwise the packed release.
Copy its plugin.json back to the repository root, commit the source and
fixtures, and tag that exact commit. Upload that release's policies/*.json files to
the GitHub release named in the manifest; GitHub uses each file's basename.
Publish checksums.txt too. No command here publishes or changes a remote repo.

Users install github:OWNER/REPOSITORY@TAG, list policies with plugin policies NAME,
and select one with analyze --plugin NAME --policy review. Installing a policy
does not activate it or authorize remediation. Publisher authentication uses the
configured registry trust key; content hashes alone are not identity proof.

The current test runner covers declarative informational policies. It does not
certify source binaries, hosted services, executor adapters, or live systems.
`
	return map[string][]byte{"plugin.json": append(manifestBytes, '\n'), "policies/review.json": profileBytes, SuiteFile: append(suiteBytes, '\n'), "README.md": []byte(readme), ".gitignore": []byte("/dist/\n/.cloudslash-author*\n/.cloudslash-write-*\n")}, nil
}
