// SPDX-License-Identifier: AGPL-3.0-or-later
package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

// limitBuffer bounds memory even when the server omits Content-Length.
type limitBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *limitBuffer) Bytes() []byte { return b.buffer.Bytes() }

func (b *limitBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		return 0, fmt.Errorf("policy profile exceeds %d bytes", b.limit)
	}
	return b.buffer.Write(p)
}

// VerifyPolicyProfile validates exact bytes, schema semantics and the release binding.
func VerifyPolicyProfile(data []byte, descriptor manifest.PolicyProfile) (core.Profile, error) {
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.ToLower(descriptor.SHA256) {
		return core.Profile{}, fmt.Errorf("policy profile %q checksum mismatch", descriptor.ID)
	}
	profile, err := core.ParseInformationalProfile(data)
	if err != nil {
		return profile, fmt.Errorf("policy profile %q: %w", descriptor.ID, err)
	}
	if profile.ID != descriptor.ID || profile.Version != descriptor.Version {
		return core.Profile{}, fmt.Errorf("policy profile %q identity/version mismatch", descriptor.ID)
	}
	return profile, nil
}

// installPolicyProfiles runs in the unpublished staging directory. A bad or
// missing policy invalidates the whole install, including a new binary.
func (r *Resolver) installPolicyProfiles(dir string, m *manifest.Manifest) error {
	for _, descriptor := range m.PolicyProfiles {
		output := &limitBuffer{limit: manifest.MaxPolicyProfileBytes}
		if _, err := r.downloadTo(descriptor.URL, output); err != nil {
			return fmt.Errorf("download policy %q: %w", descriptor.ID, err)
		}
		if _, err := VerifyPolicyProfile(output.Bytes(), descriptor); err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(descriptor.RelativePath()))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, output.Bytes(), 0644); err != nil {
			return err
		}
	}
	return nil
}

// LoadInstalledPolicy verifies the install record and exact content before
// returning a policy to CLI/TUI analysis. Hashes detect post-install changes;
// publisher authentication additionally depends on the configured trust key.
func (r *Resolver) LoadInstalledPolicy(name, id string) (core.Profile, error) {
	if !manifest.ValidPackageName(name) || !manifest.ValidPackageName(id) {
		return core.Profile{}, fmt.Errorf("invalid plugin or policy name")
	}
	m, _, err := r.installedManifest(name)
	if err != nil {
		return core.Profile{}, err
	}
	dir := filepath.Join(r.PluginsDir(), name)

	for _, descriptor := range m.PolicyProfiles {
		if descriptor.ID != id {
			continue
		}
		raw, err := readBoundedRegular(filepath.Join(dir, filepath.FromSlash(descriptor.RelativePath())), manifest.MaxPolicyProfileBytes)
		if err != nil {
			return core.Profile{}, err
		}
		return VerifyPolicyProfile(raw, descriptor)
	}
	return core.Profile{}, fmt.Errorf("plugin %q does not provide policy %q", name, id)
}

func readBoundedRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("invalid or oversized policy installation file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("policy installation file exceeds size limit")
	}
	return data, nil
}

// InstalledSource returns the recorded repository without modifying the signed
// manifest. Updates follow the verified installation source, not an inferred URL.
func (r *Resolver) InstalledSource(name string) (string, error) {
	_, record, err := r.installedManifest(name)
	if err != nil {
		return "", err
	}
	return record.Source, nil
}

func (r *Resolver) installedManifest(name string) (*manifest.Manifest, *lockFile, error) {
	if !manifest.ValidPackageName(name) {
		return nil, nil, fmt.Errorf("invalid package name")
	}
	dir := filepath.Join(r.PluginsDir(), name)
	manifestBytes, err := readBoundedRegular(filepath.Join(dir, "plugin.json"), 4<<20)
	if err != nil {
		return nil, nil, err
	}
	m, err := manifest.Parse(manifestBytes)
	if err != nil {
		return nil, nil, err
	}
	lockBytes, err := readBoundedRegular(filepath.Join(dir, ".lock.json"), 64<<10)
	if err != nil {
		return nil, nil, fmt.Errorf("policy requires a verified install record: %w", err)
	}
	var lock lockFile
	if err := json.Unmarshal(lockBytes, &lock); err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(manifestBytes)
	if m.Name != name || lock.Name != name || lock.Version != m.Version || lock.ManifestSHA256 != hex.EncodeToString(sum[:]) {
		return nil, nil, fmt.Errorf("installed manifest does not match its install record")
	}
	if strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY")) != "" {
		key, ok := PinnedPublicKey()
		if !ok {
			return nil, nil, fmt.Errorf("invalid registry public key")
		}
		if err := verifySDKManifestSignature(m, key); err != nil {
			return nil, nil, err
		}
	}
	return m, &lock, nil
}

// InstalledPolicies lists only profiles whose installed manifest and artifacts
// pass the same verification used when loading them for analysis.
func (r *Resolver) InstalledPolicies(name string) ([]manifest.PolicyProfile, error) {
	m, _, err := r.installedManifest(name)
	if err != nil {
		return nil, err
	}
	for _, descriptor := range m.PolicyProfiles {
		if _, err := r.LoadInstalledPolicy(name, descriptor.ID); err != nil {
			return nil, err
		}
	}
	return append([]manifest.PolicyProfile{}, m.PolicyProfiles...), nil
}
