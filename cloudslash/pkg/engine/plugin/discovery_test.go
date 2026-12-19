package plugin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFindPluginInInstalledBundle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".cloudslash", "plugins", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cloudslash-plugin-demo")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if err := os.WriteFile(path, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindPlugin("cloudslash-plugin-demo")
	if err != nil {
		t.Fatal(err)
	}
	if got != path {
		t.Fatalf("FindPlugin = %q, want %q", got, path)
	}
}
