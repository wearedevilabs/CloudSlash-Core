package pluginpackage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func multiProject(t *testing.T) string {
	t.Helper()
	dir := fixture(t)
	m, err := loadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "policies/review.json"))
	if err != nil {
		t.Fatal(err)
	}
	extra := []byte(strings.Replace(string(raw), `"id": "review"`, `"id": "energy"`, 1))
	descriptor := m.PolicyProfiles[0]
	descriptor.ID = "energy"
	descriptor.URL = strings.Replace(descriptor.URL, "review.json", "energy.json", 1)
	descriptor.SHA256 = checksum(extra)
	m.PolicyProfiles = append(m.PolicyProfiles, descriptor)
	manifestBytes, _ := json.Marshal(m)
	suiteBytes, _ := os.ReadFile(filepath.Join(dir, SuiteFile))
	var suite Suite
	if err := json.Unmarshal(suiteBytes, &suite); err != nil {
		t.Fatal(err)
	}
	original := append([]Case{}, suite.Cases...)
	for _, tc := range original {
		tc.Name = "energy " + tc.Name
		tc.PolicyID = "energy"
		suite.Cases = append(suite.Cases, tc)
	}
	suiteBytes, _ = json.Marshal(suite)
	for name, content := range map[string][]byte{"plugin.json": manifestBytes, "policies/energy.json": extra, SuiteFile: suiteBytes} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestMultiProfileProjectSaveBuildAndCheckpoint(t *testing.T) {
	dir := multiProject(t)
	p, err := OpenPolicyProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Draft.AdditionalProfiles) != 1 {
		t.Fatal("additional profile missing")
	}
	p.Draft.Profile = strings.ReplaceAll(p.Draft.Profile, "Review the source observation", "Primary edited")
	p.Draft.AdditionalProfiles["energy"] = strings.ReplaceAll(p.Draft.AdditionalProfiles["energy"], "Review the source observation", "Energy edited")
	if err := SaveDraftCheckpoint(dir, p.Revision, p.Draft); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadDraftCheckpoint(dir, p.Revision)
	if err != nil || restored.AdditionalProfiles["energy"] != p.Draft.AdditionalProfiles["energy"] {
		t.Fatal("checkpoint lost extra profile", err)
	}
	saved, err := SavePolicyProject(context.Background(), dir, p.Revision, p.Draft)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Draft.AdditionalProfiles["energy"] != p.Draft.AdditionalProfiles["energy"] {
		t.Fatal("edit lost")
	}
	output, err := Build(context.Background(), dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := Test(context.Background(), output); err != nil || n != 6 {
		t.Fatalf("complete package fixtures: %d %v", n, err)
	}
}

func TestMultiProfileDraftCannotChangeDeclaredSet(t *testing.T) {
	for _, change := range []string{"missing", "unknown", "invalid"} {
		t.Run(change, func(t *testing.T) {
			dir := multiProject(t)
			p, err := OpenPolicyProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "missing":
				delete(p.Draft.AdditionalProfiles, "energy")
			case "unknown":
				p.Draft.AdditionalProfiles["other"] = p.Draft.AdditionalProfiles["energy"]
				delete(p.Draft.AdditionalProfiles, "energy")
			case "invalid":
				p.Draft.AdditionalProfiles["energy"] = "invalid"
			}
			if _, err := SavePolicyProject(context.Background(), dir, p.Revision, p.Draft); err == nil {
				t.Fatal("accepted invalid package edit")
			}
			current, err := OpenPolicyProject(dir)
			if err != nil || current.Revision != p.Revision {
				t.Fatal("partially committed invalid package")
			}
		})
	}
}

func TestMultiProfileInterruptedSaveRecoveredByBuild(t *testing.T) {
	dir := multiProject(t)
	p, err := OpenPolicyProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.Draft.Profile = strings.ReplaceAll(p.Draft.Profile, "Review the source observation", "Primary recovered")
	p.Draft.AdditionalProfiles["energy"] = strings.ReplaceAll(p.Draft.AdditionalProfiles["energy"], "Review the source observation", "Energy recovered")
	next, err := projectDraftFiles(context.Background(), p, p.Draft)
	if err != nil {
		t.Fatal(err)
	}
	journal, _ := json.Marshal(projectTransaction{p.files, next})
	if err := os.WriteFile(filepath.Join(dir, projectJournal), journal, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "policies/energy.json"), next["policies/energy.json"], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), dir, "", nil); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenPolicyProject(dir)
	if err != nil || recovered.Draft.AdditionalProfiles["energy"] != p.Draft.AdditionalProfiles["energy"] {
		t.Fatal("recovery lost profile", err)
	}
}
