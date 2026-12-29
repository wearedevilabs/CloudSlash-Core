// SPDX-License-Identifier: AGPL-3.0-or-later
// Package pluginpackage builds and tests independently distributed policy packages.
package pluginpackage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
)

const SuiteFile = "tests/policies.json"
const maxSuiteBytes = 4 << 20

type Case struct {
	Name     string        `json:"name"`
	PolicyID string        `json:"policy_id"`
	Input    core.Envelope `json:"input"`
	WantCRNs []string      `json:"want_crns"`
}
type Suite struct {
	SchemaVersion int    `json:"schema_version"`
	Cases         []Case `json:"cases"`
}

func checksum(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func readFile(dir, path string, limit int64) ([]byte, error) {
	// os.Root confines even symlink resolution to the package, for shared CLI/CI use.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("invalid or oversized package file %q", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("package file %q exceeds size limit", path)
	}
	return data, nil
}

func loadManifest(dir string) (*manifest.Manifest, error) {
	data, err := readFile(dir, "plugin.json", 4<<20)
	if err != nil {
		return nil, err
	}
	return manifest.Parse(data)
}

// Pack produces a new, self-contained policy release directory. No author code
// or network request is executed. Binary and hosted runtime packaging are refused.
// Updated content gets new hashes, and an old signature is never copied forward.
func Pack(ctx context.Context, source, output string) error {
	files, err := preparePolicyFiles(ctx, source)
	if err != nil {
		return err
	}
	return writeNewDirectory(ctx, output, files)
}

func preparePolicyFiles(ctx context.Context, source string) (map[string][]byte, error) {
	root, unlock, err := lockProject(source)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := recoverProject(source, root); err != nil {
		return nil, err
	}
	m, err := loadManifest(source)
	if err != nil {
		return nil, err
	}
	if m.Type != "policy-pack" || m.IsBinaryType() || (m.Entrypoints != nil && m.Entrypoints.Hosted != nil) || len(m.PolicyProfiles) == 0 {
		return nil, errors.New("build currently supports data-only policy packages; binary/hosted plugins require their own build pipeline")
	}
	files := map[string][]byte{}
	for i := range m.PolicyProfiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		descriptor := &m.PolicyProfiles[i]
		raw, err := readFile(source, descriptor.RelativePath(), manifest.MaxPolicyProfileBytes)
		if err != nil {
			return nil, err
		}
		descriptor.SHA256 = checksum(raw)
		if _, err := registry.VerifyPolicyProfile(raw, *descriptor); err != nil {
			return nil, err
		}
		files[descriptor.RelativePath()] = raw
	}
	suite, err := readFile(source, SuiteFile, maxSuiteBytes)
	if err != nil {
		return nil, fmt.Errorf("release requires policy fixtures: %w", err)
	}
	files[SuiteFile] = suite
	m.Signature = ""
	manifestBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	files["plugin.json"] = append(manifestBytes, '\n')
	// Evaluate exactly the bytes being packaged, before publishing any output.
	if _, err := testFiles(ctx, m, files); err != nil {
		return nil, err
	}
	addChecksums(files)
	return files, nil
}

func addChecksums(files map[string][]byte) {
	names := make([]string, 0, len(files))
	for name := range files {
		if name != "checksums.txt" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var sums strings.Builder
	for _, name := range names {
		fmt.Fprintf(&sums, "%s  %s\n", checksum(files[name]), name)
	}
	files["checksums.txt"] = []byte(sums.String())
}

// Test runs bounded JSON fixtures through the same core used for real analysis.
func Test(ctx context.Context, dir string) (int, error) {
	m, err := loadManifest(dir)
	if err != nil {
		return 0, err
	}
	files := map[string][]byte{}
	for _, descriptor := range m.PolicyProfiles {
		data, err := readFile(dir, descriptor.RelativePath(), manifest.MaxPolicyProfileBytes)
		if err != nil {
			return 0, err
		}
		files[descriptor.RelativePath()] = data
	}
	files[SuiteFile], err = readFile(dir, SuiteFile, maxSuiteBytes)
	if err != nil {
		return 0, err
	}
	return testFiles(ctx, m, files)
}

func testFiles(ctx context.Context, m *manifest.Manifest, files map[string][]byte) (int, error) {
	profiles := map[string]core.Profile{}
	for _, descriptor := range m.PolicyProfiles {
		profile, err := registry.VerifyPolicyProfile(files[descriptor.RelativePath()], descriptor)
		if err != nil {
			return 0, err
		}
		profiles[descriptor.ID] = profile
	}
	var suite Suite
	decoder := json.NewDecoder(bytes.NewReader(files[SuiteFile]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&suite); err != nil {
		return 0, fmt.Errorf("policy fixtures: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return 0, errors.New("policy fixtures must contain one JSON object")
	}
	if suite.SchemaVersion != 1 || len(suite.Cases) == 0 || len(suite.Cases) > 100 {
		return 0, errors.New("policy fixtures require schema_version 1 and 1–100 cases")
	}
	seen := map[string]bool{}
	covered := map[string]bool{}
	for _, tc := range suite.Cases {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if strings.TrimSpace(tc.Name) == "" || seen[tc.Name] {
			return 0, errors.New("policy fixture names must be nonempty and unique")
		}
		seen[tc.Name] = true
		profile, ok := profiles[tc.PolicyID]
		if !ok {
			return 0, fmt.Errorf("fixture %q references unknown policy %q", tc.Name, tc.PolicyID)
		}
		snapshot, err := core.Ingest(ctx, tc.Input)
		if err != nil {
			return 0, fmt.Errorf("fixture %q: %w", tc.Name, err)
		}
		result, err := core.Analyze(ctx, snapshot, profile, nil)
		if err != nil {
			return 0, fmt.Errorf("fixture %q: %w", tc.Name, err)
		}
		got := make([]string, 0, len(result.Findings))
		for _, finding := range result.Findings {
			got = append(got, finding.CRN)
		}
		want := append([]string{}, tc.WantCRNs...)
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			return 0, fmt.Errorf("fixture %q: finding targets = %v, want %v", tc.Name, got, want)
		}
		covered[tc.PolicyID] = true
	}
	for id := range profiles {
		if !covered[id] {
			return 0, fmt.Errorf("policy %q has no fixture coverage", id)
		}
	}
	return len(suite.Cases), nil
}

// Only a newly created directory is eligible for cleanup on failure. Existing
// output, including symlinks, is never overwritten. The manifest is written last.
func writeNewDirectory(ctx context.Context, dir string, files map[string][]byte) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0755); err != nil {
		return fmt.Errorf("create output (must not exist): %w", err)
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(dir)
		}
	}()
	names := make([]string, 0, len(files))
	for name := range files {
		if name != "plugin.json" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if _, exists := files["plugin.json"]; exists {
		names = append(names, "plugin.json")
	}
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if err = os.WriteFile(target, files[name], 0644); err != nil {
			return err
		}
	}
	complete = true
	return nil
}
