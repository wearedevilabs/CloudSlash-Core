package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRouterAcceptsCommunityCapability(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"schema_version":2,"name":"example","version":"1.0.0","type":"custom-widget","description":"Example extension","capabilities":{"custom.export":true}}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	router := NewPluginRouter()
	plugins := []DiscoveredPlugin{{Name: "example", ProviderName: "example", BinaryPath: filepath.Join(dir, "cloudslash-plugin-example")}}
	if err := router.InitializeRouter(context.Background(), plugins); err != nil {
		t.Fatal(err)
	}
	if _, err := router.RouteByCapability("custom.export", ""); err != nil {
		t.Fatal(err)
	}
}

func TestRouterRejectsMissingManifest(t *testing.T) {
	router := NewPluginRouter()
	plugins := []DiscoveredPlugin{{Name: "example", ProviderName: "example", BinaryPath: filepath.Join(t.TempDir(), "cloudslash-plugin-example")}}
	if err := router.InitializeRouter(context.Background(), plugins); err == nil {
		t.Fatal("expected missing manifest to fail routing")
	}
}

func TestRouterKeepsValidPluginWhenAnotherManifestIsMissing(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"schema_version":2,"name":"example","version":"1.0.0","type":"custom-widget","description":"Example extension","capabilities":{"custom.export":true}}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	plugins := []DiscoveredPlugin{
		{Name: "broken", ProviderName: "broken", BinaryPath: filepath.Join(t.TempDir(), "cloudslash-plugin-broken")},
		{Name: "example", ProviderName: "example", BinaryPath: filepath.Join(dir, "cloudslash-plugin-example")},
	}
	router := NewPluginRouter()
	if err := router.InitializeRouter(context.Background(), plugins); err != nil {
		t.Fatal(err)
	}
	if _, err := router.RouteByCapability("custom.export", ""); err != nil {
		t.Fatal(err)
	}
}
