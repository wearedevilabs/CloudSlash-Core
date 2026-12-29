// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"golang.org/x/mod/semver"
)

// lockFile is the install record written next to the plugin manifest. It pins
// exactly what was installed so `plugin update` / `plugin outdated` can detect
// drift and tampering.
type lockFile struct {
	Name           string    `json:"name"`
	Version        string    `json:"version"`
	Type           string    `json:"type"`
	Source         string    `json:"source"` // "registry" or "github:owner/repo"
	InstalledAt    time.Time `json:"installed_at"`
	AssetURL       string    `json:"asset_url"`
	AssetSHA256    string    `json:"asset_sha256"`
	ManifestSHA256 string    `json:"manifest_sha256"`
}

// InstallRef installs a plugin from a parsed ref (registry name or
// peer-to-peer GitHub repository) following the manifest v2 flow:
// fetch manifest -> validate -> pick platform asset -> download -> verify
// sha256 -> extract -> install under ~/.cloudslash/plugins/<name>/.
//
// Registry-mediated resolution (gRPC) is used when a registry server is
// configured and the ref is a registry ref; otherwise, and as a fallback,
// the manifest is fetched peer-to-peer from GitHub.
func (r *Resolver) InstallRef(ref *Ref, cliVersion string) (*manifest.Manifest, error) {
	return r.installRef(ref, cliVersion, "", nil)
}

// InstallCatalogRef binds a catalog slug to the publisher manifest before any
// asset is downloaded or an existing installation is replaced.
func (r *Resolver) InstallCatalogRef(ref *Ref, cliVersion, expectedName string) (*manifest.Manifest, error) {
	if expectedName == "" {
		return nil, fmt.Errorf("registry: expected catalog name is required")
	}
	return r.installRef(ref, cliVersion, expectedName, nil)
}

// InstallCatalogPlugin installs a plugin from the live SaaS catalog, falling back
// to the catalog's verified binary_url + checksum when the repository manifest
// omits platform assets.
func (r *Resolver) InstallCatalogPlugin(ref *Ref, cliVersion string, listed *CatalogPlugin) (*manifest.Manifest, error) {
	if listed == nil || listed.Name == "" {
		return nil, fmt.Errorf("registry: catalog plugin metadata is required")
	}
	return r.installRef(ref, cliVersion, listed.Name, listed)
}

func (r *Resolver) installRef(ref *Ref, cliVersion, expectedName string, listed *CatalogPlugin) (*manifest.Manifest, error) {
	m, manifestURL, err := r.resolveManifest(ref)
	platform := runtime.GOOS + "/" + runtime.GOARCH
	if (err != nil || len(m.Assets) == 0) && listed != nil && listed.BinaryURL != "" {
		if m == nil {
			m = &manifest.Manifest{
				SchemaVersion: 2,
				Name:          listed.Name,
				Version:       listed.Version,
				Type:          listed.Type,
				Description:   listed.Description,
				Source:        listed.Repository,
			}
		}
		if m.SchemaVersion < 2 {
			m.SchemaVersion = 2
		}
		if m.Entrypoints == nil {
			m.Entrypoints = &manifest.Entrypoints{}
		}
		if m.Entrypoints.Binary == nil {
			cmdName := filepath.Base(listed.BinaryURL)
			if cmdName == "" || cmdName == "." || cmdName == "/" {
				cmdName = "./" + listed.Name
			}
			m.Entrypoints.Binary = &manifest.BinaryEntrypoint{
				Protocol: manifest.ProtocolGoPlugin,
				Command:  cmdName,
			}
		} else if m.Entrypoints.Binary.Command == "" {
			m.Entrypoints.Binary.Command = filepath.Base(listed.BinaryURL)
		}
		if _, assetErr := m.AssetFor(platform); assetErr != nil && binaryURLMatchesPlatform(listed.BinaryURL, runtime.GOOS, runtime.GOARCH) {
			m.Assets = append(m.Assets, manifest.Asset{
				Platform: platform,
				URL:      listed.BinaryURL,
				SHA256:   listed.Checksum,
			})
		}
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if expectedName != "" && m.Name != expectedName {
		return nil, fmt.Errorf("registry: catalog name %q does not match publisher manifest %q", expectedName, m.Name)
	}

	if err := m.Validate(); err != nil {
		return m, err
	}
	if keySetting := strings.TrimSpace(os.Getenv("CLOUDSLASH_REGISTRY_PUBLIC_KEY")); keySetting != "" {
		pub, ok := PinnedPublicKey()
		if !ok {
			return m, fmt.Errorf("registry: CLOUDSLASH_REGISTRY_PUBLIC_KEY is invalid")
		}
		if m.Signature == "" {
			return m, fmt.Errorf("registry: manifest for %s is unsigned", m.Name)
		}
		if err := verifySDKManifestSignature(m, pub); err != nil {
			return m, fmt.Errorf("registry: verify manifest for %s: %w", m.Name, err)
		}
	}

	// Enforce the minimum core version.
	if m.CloudSlashMinVersion != "" && cliVersion != "" {
		if semver.IsValid(semverV(cliVersion)) && semver.Compare(semverV(cliVersion), semverV(m.CloudSlashMinVersion)) < 0 {
			return m, fmt.Errorf("registry: %s %s requires cloudslash >= %s (you have %s)",
				m.Name, m.Version, m.CloudSlashMinVersion, cliVersion)
		}
	}

	if !m.IsBinaryType() && m.Entrypoints != nil && m.Entrypoints.Hosted != nil {
		return m, fmt.Errorf("registry: %s is hosted-only; add it to an organization in the CloudSlash app", m.Name)
	}
	if !m.IsBinaryType() {
		// Data-only plugin (policy pack, unknown type): manifest is the
		// payload; install it as-is.
		if err := r.installDataPlugin(m, manifestURL, ref); err != nil {
			return nil, err
		}
		return m, nil
	}

	platform = runtime.GOOS + "/" + runtime.GOARCH
	asset, err := m.AssetFor(platform)
	if err != nil {
		return m, err
	}

	pluginsRoot := r.PluginsDir()
	if err := os.MkdirAll(pluginsRoot, 0o755); err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	pluginDir := filepath.Join(pluginsRoot, m.Name)
	stageDir, err := os.MkdirTemp(pluginsRoot, ".install-"+m.Name+"-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)

	// Download to a temp file first; verify before anything is trusted.
	tmp, err := os.CreateTemp(stageDir, ".download-")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	size, err := r.downloadTo(asset.URL, tmp)
	tmp.Close()
	if err != nil {
		return m, fmt.Errorf("registry: download %s: %w", asset.URL, err)
	}
	_ = size

	got, err := fileSHA256(tmpName)
	if err != nil {
		return m, err
	}
	if got != strings.ToLower(asset.SHA256) {
		return m, fmt.Errorf("registry: integrity check FAILED for %s: manifest says %s, download is %s — refusing to install",
			m.Name, asset.SHA256, got)
	}

	// Install: extract archive (or copy raw binary) into the plugin dir.
	binPath, err := installAsset(tmpName, stageDir, m)
	if err != nil {
		return m, err
	}
	_ = binPath
	if err := os.Remove(tmpName); err != nil {
		return m, err
	}

	if len(m.PolicyProfiles) > 0 {
		if err := r.installPolicyProfiles(stageDir, m); err != nil {
			return m, err
		}
	}

	// Persist manifest + lock record.
	manifestPath := filepath.Join(stageDir, "plugin.json")
	if err := manifest.WriteFile(manifestPath, m); err != nil {
		return m, err
	}
	manSHA, _ := fileSHA256(manifestPath)

	src := "registry"
	if ref.GitHub {
		src = "github:" + ref.Owner + "/" + ref.Repo
	}
	lock := lockFile{
		Name:           m.Name,
		Version:        m.Version,
		Type:           m.Type,
		Source:         src,
		InstalledAt:    time.Now().UTC(),
		AssetURL:       asset.URL,
		AssetSHA256:    got,
		ManifestSHA256: manSHA,
	}
	lockBytes, _ := json.MarshalIndent(lock, "", "  ")
	if err := os.WriteFile(filepath.Join(stageDir, ".lock.json"), lockBytes, 0o644); err != nil {
		return m, fmt.Errorf("registry: write lock: %w", err)
	}
	if err := replacePluginDirectory(stageDir, pluginDir); err != nil {
		return m, err
	}

	return m, nil
}

func verifySDKManifestSignature(m *manifest.Manifest, pub ed25519.PublicKey) error {
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("invalid manifest signature encoding")
	}
	unsigned := *m
	unsigned.Signature = ""
	canonical, err := json.Marshal(&unsigned)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, canonical, sig) {
		return fmt.Errorf("manifest signature mismatch")
	}
	return nil
}

// binaryURLMatchesPlatform guards the single-URL catalog fallback so a binary
// explicitly named for another OS/arch (e.g. `_linux_amd64` on darwin/arm64)
// is never silently installed on the wrong host.
func binaryURLMatchesPlatform(rawURL, goos, goarch string) bool {
	base := strings.ToLower(filepath.Base(rawURL))
	knownOS := []string{"darwin", "linux", "windows"}
	for _, osName := range knownOS {
		if strings.Contains(base, "_"+osName+"_") || strings.Contains(base, "-"+osName+"-") || strings.HasSuffix(base, "_"+osName) {
			if osName != strings.ToLower(goos) {
				return false
			}
		}
	}
	knownArch := []string{"amd64", "arm64", "x86_64", "386"}
	for _, arch := range knownArch {
		if strings.Contains(base, "_"+arch) || strings.Contains(base, "-"+arch) {
			norm := arch
			if norm == "x86_64" {
				norm = "amd64"
			}
			if norm != strings.ToLower(goarch) {
				return false
			}
		}
	}
	return true
}

// replacePluginDirectory keeps an existing install intact until the new bundle
// has passed download, checksum, extraction, and manifest writes.
func replacePluginDirectory(stageDir, pluginDir string) error {
	backupDir, err := os.MkdirTemp(filepath.Dir(pluginDir), ".previous-")
	if err != nil {
		return err
	}
	if err := os.Remove(backupDir); err != nil {
		return err
	}
	hadPrevious := false
	if _, err := os.Stat(pluginDir); err == nil {
		if err := os.Rename(pluginDir, backupDir); err != nil {
			return err
		}
		hadPrevious = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stageDir, pluginDir); err != nil {
		if hadPrevious {
			_ = os.Rename(backupDir, pluginDir)
		}
		return err
	}
	if hadPrevious {
		_ = os.RemoveAll(backupDir)
	}
	return nil
}

// resolveManifest obtains the manifest for a ref: registry first (when
// configured), peer-to-peer GitHub otherwise and on registry miss.
func (r *Resolver) resolveManifest(ref *Ref) (*manifest.Manifest, string, error) {
	if ref.GitHub {
		m, url, err := r.FetchGitHubManifest(ref)
		return m, url, err
	}
	// Registry refs: consult the gRPC/HTTP registry client when available.
	if r.registryClient != nil {
		m, err := r.registryClient.ResolveForInstall(ref, runtime.GOOS+"/"+runtime.GOARCH)
		if err == nil {
			return m, "", nil
		}
		// Fall through to legacy index + GitHub probing on miss.
	}
	// Legacy v1 index path.
	pkg, err := r.findInLegacyIndex(ref.Name)
	if err != nil {
		return nil, "", err
	}
	if pkg != nil && pkg.Type == PackageTypePlugin {
		// v1 plugins are installed by the legacy flow via the plugin command;
		// surface a manifest from the index entry when possible.
		m := &manifest.Manifest{
			SchemaVersion: manifest.SchemaVersion,
			Name:          pkg.Name,
			Version:       pkg.Version,
			Type:          "provider",
			Description:   pkg.Description,
			Author:        &manifest.Person{Name: pkg.Author},
			Tags:          pkg.Tags,
		}
		return m, "", nil
	}
	return nil, "", fmt.Errorf("registry: %q not found (use github:owner/repo for peer-to-peer install)", ref.Name)
}

// installDataPlugin installs a non-binary plugin (manifest + repo files) under
// the plugin directory.
func (r *Resolver) installDataPlugin(m *manifest.Manifest, manifestURL string, ref *Ref) error {
	pluginDir := filepath.Join(r.PluginsDir(), m.Name)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return err
	}
	if len(m.PolicyProfiles) > 0 {
		if err := r.installPolicyProfiles(pluginDir, m); err != nil {
			return err
		}
	}
	manifestPath := filepath.Join(pluginDir, "plugin.json")
	if err := manifest.WriteFile(manifestPath, m); err != nil {
		return err
	}
	manSHA, _ := fileSHA256(manifestPath)
	src := "registry"
	if ref != nil && ref.GitHub {
		src = "github:" + ref.Owner + "/" + ref.Repo
	}
	lock := lockFile{
		Name:           m.Name,
		Version:        m.Version,
		Type:           m.Type,
		Source:         src,
		InstalledAt:    time.Now().UTC(),
		ManifestSHA256: manSHA,
	}
	lockBytes, _ := json.MarshalIndent(lock, "", "  ")
	if err := os.WriteFile(filepath.Join(pluginDir, ".lock.json"), lockBytes, 0o644); err != nil {
		return err
	}
	// For policy packs hosted on GitHub, pull the declared rule files.
	if m.Type == "policy-pack" && ref != nil && ref.GitHub && m.Entrypoints != nil && m.Entrypoints.Policies != "" {
		base := ref.GitHubBase() + "/"
		glob := m.Entrypoints.Policies
		dir := strings.TrimSuffix(strings.SplitN(glob, "/", 2)[0], "*")
		data, err := r.httpGet(base + strings.TrimPrefix(glob, dir))
		if err == nil && len(data) > 0 {
			os.WriteFile(filepath.Join(pluginDir, filepath.Base(glob)), data, 0o644)
		}
	}
	return nil
}

// installAsset places the downloaded artifact into the plugin directory.
// .tar.gz archives are extracted; raw binaries are copied to the declared
// command name. Returns the binary path.
func installAsset(archivePath, pluginDir string, m *manifest.Manifest) (string, error) {
	command := m.Entrypoints.Binary.Command
	if command == "" || filepath.Base(command) != command || command == "." || command == ".." {
		return "", fmt.Errorf("registry: invalid binary command %q", command)
	}
	target := filepath.Join(pluginDir, command)

	f, err := os.Open(archivePath)
	if err != nil {
		return target, err
	}
	var header [2]byte
	_, readErr := io.ReadFull(f, header[:])
	f.Close()
	if readErr == nil && header == [2]byte{0x1f, 0x8b} {
		return target, extractTarGZ(archivePath, pluginDir, command)
	}

	// Raw binary.
	if err := copyFile(archivePath, target); err != nil {
		return target, err
	}
	return target, os.Chmod(target, 0o755)
}

// extractTarGZ extracts a tar.gz archive, locating the entry whose base name
// matches the declared command and placing it at <pluginDir>/<command>.
// Other entries are extracted alongside, preserving relative paths.
func extractTarGZ(archivePath, pluginDir, command string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		// Guard against path traversal: only safe relative paths.
		clean := filepath.Clean(hdr.Name)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
			return fmt.Errorf("registry: unsafe archive path %q", hdr.Name)
		}
		dst := filepath.Join(pluginDir, clean)
		if filepath.Base(clean) == command {
			dst = filepath.Join(pluginDir, command)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := writeTarFile(tr, dst, hdr.Mode); err != nil {
			return err
		}
		if filepath.Base(clean) == command || clean == command {
			found = true
		}
	}

	if !found {
		// The archive didn't contain the declared command at a predictable
		// path; try to promote a single executable-looking entry.
		return fmt.Errorf("registry: archive does not contain %q", command)
	}
	return os.Chmod(filepath.Join(pluginDir, command), 0o755)
}

func writeTarFile(r io.Reader, dst string, mode int64) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(mode))
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, r)
	return err
}

func (r *Resolver) downloadTo(url string, w io.Writer) (int64, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if r.githubToken != "" && strings.Contains(url, "github.com") {
		req.Header.Set("Authorization", "Bearer "+r.githubToken)
	}
	client := r.httpClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.Copy(w, resp.Body)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return os.Chmod(dst, 0o755)
}

// semverV normalizes a bare "2.1.0" to "v2.1.0" for x/mod/semver.
func semverV(v string) string {
	if !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

// findInLegacyIndex looks up a name in the v1 registry index; nil, nil when
// absent.
func (r *Resolver) findInLegacyIndex(name string) (*Package, error) {
	c := NewClient()
	idx, err := c.FetchIndex()
	if err != nil {
		return nil, nil // index unreachable -> caller falls back to GitHub
	}
	for i := range idx.Packages {
		if idx.Packages[i].Name == name {
			return &idx.Packages[i], nil
		}
	}
	return nil, nil
}
