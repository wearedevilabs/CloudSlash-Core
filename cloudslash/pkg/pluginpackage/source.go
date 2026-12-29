// SPDX-License-Identifier: AGPL-3.0-or-later
package pluginpackage

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	"github.com/DrSkyle/cloudslash/v2/pkg/registry"
	"golang.org/x/mod/modfile"
)

//go:embed templates/source/*
var sourceTemplates embed.FS

// SourceOptions identifies the author project and a real v3 SDK checkout.
// SDKPath is explicit because this development SDK has no pinned public release.
type SourceOptions struct {
	Name       string
	Repository string
	SDKPath    string
}

// CreateSource creates a bounded v3 source project. It never builds, installs,
// publishes, or executes generated code. Existing directories are not changed.
func sourceFiles(ctx context.Context, options SourceOptions) (map[string][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !manifest.ValidPackageName(options.Name) {
		return nil, errors.New("invalid source package name")
	}
	module := "cloudslash-plugin-" + options.Name
	if options.Repository != "" {
		ref, err := registry.ParseRef("github:" + options.Repository)
		if err != nil || ref == nil || !ref.GitHub || ref.GitRef != "" {
			return nil, errors.New("repository must be GitHub owner/repository without a version")
		}
		module = "github.com/" + options.Repository
	}
	if options.SDKPath == "" {
		return nil, errors.New("v3 source authoring requires --sdk-path pointing to a CloudSlash SDK checkout (cloudslash/sdk)")
	}
	sdkPath, err := filepath.Abs(options.SDKPath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(sdkPath, "go.mod"))
	if err != nil {
		return nil, errors.New("SDK checkout must contain go.mod")
	}
	sdk, err := modfile.Parse("go.mod", raw, nil)
	if err != nil || sdk.Module == nil || sdk.Module.Mod.Path != "github.com/wearedevilabs/cloudslash-plugin-sdk" || sdk.Go == nil {
		return nil, errors.New("SDK checkout has an invalid module declaration")
	}
	if info, err := os.Stat(filepath.Join(sdkPath, "shared", "v3", "remote.go")); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("SDK checkout must provide shared/v3 source transport")
	}
	grpcVersion := ""
	for _, requirement := range sdk.Require {
		if requirement.Mod.Path == "google.golang.org/grpc" {
			grpcVersion = requirement.Mod.Version
		}
	}
	if grpcVersion == "" {
		return nil, errors.New("SDK checkout must declare its gRPC dependency")
	}
	mod := new(modfile.File)
	if err := mod.AddModuleStmt(module); err != nil {
		return nil, err
	}
	if err := mod.AddGoStmt(sdk.Go.Version); err != nil {
		return nil, err
	}
	if err := mod.AddRequire("github.com/wearedevilabs/cloudslash-plugin-sdk", "v0.0.0"); err != nil {
		return nil, err
	}
	if err := mod.AddRequire("google.golang.org/grpc", grpcVersion); err != nil {
		return nil, err
	}
	if err := mod.AddReplace("github.com/wearedevilabs/cloudslash-plugin-sdk", "", sdkPath, ""); err != nil {
		return nil, err
	}
	modBytes, err := mod.Format()
	if err != nil {
		return nil, err
	}
	data := struct{ Name, Module string }{options.Name, module}
	files := map[string][]byte{"go.mod": modBytes}
	if sums, err := os.ReadFile(filepath.Join(sdkPath, "go.sum")); err == nil {
		files["go.sum"] = sums
	}
	err = fs.WalkDir(sourceTemplates, "templates/source", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := sourceTemplates.ReadFile(path)
		if err != nil {
			return err
		}
		tmpl, err := template.New(path).Delims("[[", "]]").Parse(string(raw))
		if err != nil {
			return err
		}
		var output bytes.Buffer
		if err := tmpl.Execute(&output, data); err != nil {
			return err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(path, "templates/source/"), ".tmpl")
		if name == "gitignore" {
			name = ".gitignore"
		}
		content := output.Bytes()
		if strings.HasSuffix(name, ".go") {
			content, err = format.Source(content)
			if err != nil {
				return fmt.Errorf("format source template %s: %w", name, err)
			}
		}
		files[name] = content
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func CreateSource(ctx context.Context, dir string, options SourceOptions) error {
	files, err := sourceFiles(ctx, options)
	if err != nil {
		return err
	}
	return writeNewDirectory(ctx, dir, files)
}
