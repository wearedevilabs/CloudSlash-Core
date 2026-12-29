package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

func TestSaveSnapshotUsesCanonicalCoreDigest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	g := graph.NewGraph()
	defer g.CloseAndWait()
	a := crn.New("source-a", "scope", "compute", "instance", "", "a")
	b := crn.New("source-b", "", "compute", "instance", "", "b")
	if err := g.AddNode(b, map[string]interface{}{"state": "idle", "count": 9007199254740993}); err != nil {
		t.Fatal(err)
	}
	if err := g.AddNode(a, map[string]interface{}{"state": "active"}); err != nil {
		t.Fatal(err)
	}
	if err := g.AddTypedEdge(a, b, graph.EdgeTypeUses, 1); err != nil {
		t.Fatal(err)
	}
	g.Sync()
	read := func() struct {
		CoreDigest  string `json:"core_digest"`
		CoreVersion string `json:"core_version"`
		Resources   []struct {
			CRN string `json:"crn"`
		} `json:"resources"`
	} {
		t.Helper()
		if err := SaveSnapshot(g); err != nil {
			t.Fatal(err)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, ".cloudslash", "state", "latest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var snapshot struct {
			CoreDigest  string `json:"core_digest"`
			CoreVersion string `json:"core_version"`
			Resources   []struct {
				CRN string `json:"crn"`
			} `json:"resources"`
		}
		if err := json.Unmarshal(data, &snapshot); err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	first := read()
	second := read()
	if first.CoreDigest == "" || first.CoreDigest != second.CoreDigest ||
		first.CoreVersion == "" || len(first.Resources) != 2 ||
		first.Resources[0].CRN != a.String() {
		t.Fatalf("unstable canonical snapshot: %+v vs %+v", first, second)
	}
}
