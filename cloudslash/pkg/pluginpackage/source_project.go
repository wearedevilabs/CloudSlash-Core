// SPDX-License-Identifier: AGPL-3.0-or-later
package pluginpackage

import (
	"context"
	"errors"
	"go/format"
	"golang.org/x/mod/modfile"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// SourceProject is the portable source project shared by dashboard and CLI.
// Checks format Go syntax; they never execute submitted code or claim compilation.
func SourceProject(ctx context.Context, options SourceOptions, edits map[string]string) (map[string][]byte, error) {
	files, err := sourceFiles(ctx, options)
	if err != nil {
		return nil, err
	}
	total := 0
	if len(edits) > 30 {
		return nil, errors.New("too many edited files")
	}
	for name, content := range edits {
		total += len(content)
		if len(content) > 256<<10 || total > 1<<20 || path.Clean(name) != name || strings.Contains(name, "\\") || strings.Contains(name, "..") || !(name == "main.go" || name == "README.md" || (strings.HasPrefix(name, "source/") && strings.HasSuffix(name, ".go"))) {
			return nil, errors.New("edit only main.go, README.md, or Go files under source/")
		}
		data := []byte(content)
		if strings.HasSuffix(name, ".go") {
			data, err = format.Source(data)
			if err != nil {
				return nil, errors.New("Go syntax error in " + name + ": " + err.Error())
			}
		}
		files[name] = data
	}
	mod, err := modfile.Parse("go.mod", files["go.mod"], nil)
	if err != nil {
		return nil, err
	}
	if err := mod.AddReplace("github.com/wearedevilabs/cloudslash-plugin-sdk", "", "./sdk", ""); err != nil {
		return nil, err
	}
	files["go.mod"], err = mod.Format()
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(options.SDKPath, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("SDK bundle contains symlink")
		}
		rel, err := filepath.Rel(options.SDKPath, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !(strings.HasSuffix(rel, ".go") || rel == "go.mod" || rel == "go.sum" || rel == "LICENSE" || strings.HasSuffix(rel, ".proto")) {
			return nil
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		total += len(content)
		if total > 2<<20 {
			return errors.New("source project exceeds 2 MiB")
		}
		files["sdk/"+rel] = content
		return nil
	})
	if err != nil {
		return nil, err
	}
	files["STUDIO.md"] = []byte("# CloudSlash source project\n\nThe SDK is included under sdk/. Use Go 1.26 or later.\n\nRun `go mod tidy`, `go test ./...`, and `go build -o plugin .` locally. Run `./plugin --manifest` to produce metadata for the registry. Review all generated code before running it. Syntax checking in the dashboard does not compile or execute the project. Configure TLS and authentication before exposing a hosted endpoint. Do not commit credentials.\n")
	return files, nil
}
