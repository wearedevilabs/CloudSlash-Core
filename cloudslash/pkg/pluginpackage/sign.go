package pluginpackage

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/DrSkyle/cloudslash/v2/pkg/fslock"
	"io"
	"os"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// ReadSigningKey accepts an unencrypted PKCS#8 PEM Ed25519 private key.
// Errors never include key contents. Callers must not log the returned bytes.
func ReadSigningKey(path string) (ed25519.PrivateKey, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open signing key file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !fslock.IsPrivate(info) || info.Size() > 16384 {
		return nil, errors.New("signing key must be a private regular file (mode 0600 or stricter), at most 16 KiB")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 {
		return nil, errors.New("cannot read signing key")
	}
	defer clear(raw)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return nil, errors.New("signing key must contain one PKCS#8 PRIVATE KEY PEM block")
	}
	defer clear(block.Bytes)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("invalid PKCS#8 signing key")
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("signing key must use Ed25519")
	}
	return key, nil
}

// Sign verifies exact policy bytes and replays fixtures before signing. It does
// not repair mismatched hashes, modify the input, or publish anything remotely.
func Sign(ctx context.Context, source, output string, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("invalid Ed25519 signing key")
	}
	m, err := loadManifest(source)
	if err != nil {
		return err
	}
	if m.Type != "policy-pack" || m.IsBinaryType() || (m.Entrypoints != nil && m.Entrypoints.Hosted != nil) || len(m.PolicyProfiles) == 0 {
		return errors.New("sign currently supports data-only policy packages")
	}
	files := map[string][]byte{}
	for _, descriptor := range m.PolicyProfiles {
		if err := ctx.Err(); err != nil {
			return err
		}
		files[descriptor.RelativePath()], err = readFile(source, descriptor.RelativePath(), manifest.MaxPolicyProfileBytes)
		if err != nil {
			return err
		}
	}
	files[SuiteFile], err = readFile(source, SuiteFile, maxSuiteBytes)
	if err != nil {
		return err
	}
	if _, err := testFiles(ctx, m, files); err != nil {
		return err
	}
	if err := signFiles(m, files, key); err != nil {
		return err
	}
	return writeNewDirectory(ctx, output, files)
}

func signFiles(m *manifest.Manifest, files map[string][]byte, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize {
		return errors.New("invalid Ed25519 signing key")
	}
	canonical, err := m.SigningBytes()
	if err != nil {
		return err
	}
	signature := ed25519.Sign(key, canonical)
	if !ed25519.Verify(key.Public().(ed25519.PublicKey), canonical, signature) {
		return errors.New("signing key failed self-verification")
	}
	m.Signature = base64.StdEncoding.EncodeToString(signature)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	files["plugin.json"] = append(raw, '\n')
	addChecksums(files)
	return nil
}
