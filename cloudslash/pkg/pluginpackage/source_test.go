package pluginpackage

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	v3 "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/v3"
)

func sourceSDK(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../sdk")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCreateSourcePreservesExistingAndRejectsInvalidInput(t *testing.T) {
	base := SourceOptions{Name: "demo", SDKPath: sourceSDK(t)}
	for _, name := range []string{"existing", "missing-sdk", "wrong-sdk", "invalid-name", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			options := base
			dir := filepath.Join(t.TempDir(), "project")
			switch name {
			case "existing":
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("user work"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-sdk":
				options.SDKPath = ""
			case "wrong-sdk":
				options.SDKPath = t.TempDir()
			case "invalid-name":
				options.Name = "../escape"
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if err := CreateSource(ctx, dir, options); err == nil {
				t.Fatal("expected rejection")
			}
			if name == "existing" {
				raw, err := os.ReadFile(filepath.Join(dir, "keep"))
				if err != nil || string(raw) != "user work" {
					t.Fatal("existing work changed")
				}
			} else if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("failed creation left output")
			}
		})
	}
}

func TestGeneratedSourceCompilesAndEnforcesContract(t *testing.T) {
	if os.Getenv("CLOUDSLASH_TEST_GENERATED_SOURCE") != "1" {
		t.Skip("set CLOUDSLASH_TEST_GENERATED_SOURCE=1 to compile and exercise the generated SDK project")
	}
	dir := filepath.Join(t.TempDir(), "source project")
	if err := CreateSource(context.Background(), dir, SourceOptions{Name: "fixture", SDKPath: sourceSDK(t)}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"test", "-mod=mod", "./..."}, {"build", "-mod=mod", "-o", "source-plugin", "."}} {
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generated project %v: %v\n%s", args, err, out)
		}
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(dir, "source-plugin"), "--manifest")
	cmd.Dir = dir
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Name         string                   `json:"plugin_name"`
		Capabilities map[string]v3.Capability `json:"v3_capabilities"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "cloudslash-plugin-fixture" || len(metadata.Capabilities) != 1 {
		t.Fatalf("incorrect metadata: %s", raw)
	}
	capability := metadata.Capabilities["read.inventory"]
	if err := capability.Validate(); err != nil {
		t.Fatal(err)
	}
	if capability.Role != v3.Source || capability.Effect != v3.Read || capability.AvailableIn(v3.Local) {
		t.Fatal("incorrect role or environment")
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); !os.IsNotExist(err) {
		t.Fatal("must not produce fake signed distribution manifest")
	}
	mod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if strings.Contains(string(mod), "cloudslash/v2") {
		t.Fatal("plugin depends on core")
	}
}
