package core

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The default core must never acquire provider SDKs through a direct import.
// Keep this gate independent of a networked lint service.
func TestProviderFreeImports(t *testing.T) {
	roots := []string{".", "../engine", "../graph", "../ops", "../../sdk"}
	forbidden := []string{
		"github.com/aws/aws-sdk-go",
		"github.com/Azure/azure-sdk-for-go",
		"cloud.google.com/go",
		"k8s.io/client-go",
		"github.com/linode/linodego",
		"github.com/DrSkyle/cloudslash-plugin-aws",
		"github.com/DrSkyle/cloudslash-plugin-azure",
		"github.com/DrSkyle/cloudslash-plugin-gcp",
		"github.com/DrSkyle/cloudslash-plugin-k8s",
		"/plugins/cloudslash-plugin-",
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range file.Imports {
				name, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				for _, prefix := range forbidden {
					if strings.HasPrefix(name, prefix) || strings.Contains(name, prefix) {
						t.Errorf("%s imports forbidden provider package %s", path, name)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
