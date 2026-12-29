package pluginpackage

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// Build performs validation, fixture replay, packaging and optional signing.
// Without an explicit output, identical builds reuse a verified release under
// source/dist. Changed content gets a different path; existing files are never
// replaced. Explicit output paths retain Pack's must-not-exist contract.
func Build(ctx context.Context, source, output string, key ed25519.PrivateKey) (string, error) {
	files, err := preparePolicyFiles(ctx, source)
	if err != nil {
		return "", err
	}
	var m manifest.Manifest
	if err := json.Unmarshal(files["plugin.json"], &m); err != nil {
		return "", err
	}
	if key != nil {
		if err := signFiles(&m, files, key); err != nil {
			return "", err
		}
	}
	if output != "" {
		return output, writeNewDirectory(ctx, output, files)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	parent := filepath.Join(source, "dist")
	if err := os.MkdirAll(parent, 0755); err != nil {
		return "", err
	}
	output = filepath.Join(parent, m.Name+"-"+checksum(files["checksums.txt"])[:16])
	err = writeNewDirectory(ctx, output, files)
	if err == nil {
		return output, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	// A release directory is reusable only if its complete tree is identical.
	// Refuse symlinks and extra files, including accidentally copied secrets.
	err = filepath.WalkDir(output, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("release contains a symlink")
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(output, path)
		if err != nil {
			return err
		}
		if _, ok := files[filepath.ToSlash(rel)]; !ok {
			return fmt.Errorf("release contains unexpected file %s", rel)
		}
		return nil
	})
	if err == nil {
		for name, want := range files {
			if err = ctx.Err(); err != nil {
				break
			}
			var got []byte
			got, err = readFile(output, name, int64(len(want)))
			if err != nil {
				break
			}
			if !bytes.Equal(got, want) {
				err = fmt.Errorf("release file %s differs", name)
				break
			}
		}
	}
	if err != nil {
		return "", fmt.Errorf("existing build output was changed; preserve or move %s before rebuilding: %w", output, err)
	}
	return output, nil
}
