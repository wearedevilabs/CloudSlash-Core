// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
)

// UploadArtifacts uploads the contents of outputDir to the configured sink.
// The sink is determined by the s3Target URL scheme; callers may also inject a
// custom storage.ArtifactSink via Engine.ArtifactSink for non-S3 targets.
func (e *Engine) UploadArtifacts(ctx context.Context) error {
	var sink storage.ArtifactSink
	var err error

	if e.ArtifactSink != nil {
		sink = e.ArtifactSink
	} else if e.s3Target != "" {
		sink, err = newArtifactSink(e.s3Target)
		if err != nil {
			return err
		}
	} else {
		return nil
	}
	defer sink.Close()

	e.Logger.Info("Uploading artifacts", "target", e.s3Target)

	return filepath.Walk(e.outputDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(e.outputDir, path)
		if err != nil {
			return err
		}
		// Ensure forward slashes for object keys even on Windows.
		relPath = strings.ReplaceAll(relPath, "\\", "/")

		f, err := os.Open(path)
		if err != nil {
			return err
		}

		if uerr := sink.Upload(ctx, relPath, f); uerr != nil {
			f.Close()
			e.Logger.Warn("Failed to upload artifact", "file", relPath, "error", uerr)
			// Continue uploading other files even if one fails.
			return nil
		}

		if cerr := f.Close(); cerr != nil {
			e.Logger.Warn("Failed to close artifact file", "file", relPath, "error", cerr)
		}

		return nil
	})
}
