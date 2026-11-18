package pluginpackage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProjectSaveConflictAndCheckpoint(t *testing.T) {
	dir := fixture(t)
	p, err := OpenPolicyProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	bad := PolicyDraft{Profile: "unfinished", Fixtures: p.Draft.Fixtures}
	if err := SaveDraftCheckpoint(dir, p.Revision, bad); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadDraftCheckpoint(dir, p.Revision)
	if err != nil || !reflect.DeepEqual(restored, bad) {
		t.Fatalf("checkpoint: %v", err)
	}
	unchanged, err := OpenPolicyProject(dir)
	if err != nil || unchanged.Revision != p.Revision {
		t.Fatal("draft activated prematurely")
	}
	if _, err := SavePolicyProject(context.Background(), dir, p.Revision, bad); err == nil {
		t.Fatal("committed invalid draft")
	}
	draft := p.Draft
	draft.Profile = strings.ReplaceAll(draft.Profile, "Review the source observation", "New title")
	saved, err := SavePolicyProject(context.Background(), dir, p.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision == p.Revision || !reflect.DeepEqual(saved.Draft, draft) {
		t.Fatal("save did not persist edit")
	}
	if _, err := SavePolicyProject(context.Background(), dir, p.Revision, p.Draft); err == nil {
		t.Fatal("overwrote concurrent change")
	}
	if _, err := Build(context.Background(), dir, "", nil); err != nil {
		t.Fatal(err)
	}
}

func TestProjectCrashRecoveryAndExternalConflict(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "recover", true: "conflict"}[conflict], func(t *testing.T) {
			dir := fixture(t)
			p, err := OpenPolicyProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			draft := p.Draft
			draft.Profile = strings.ReplaceAll(draft.Profile, "Review the source observation", "Recovered title")
			after, err := draftFiles(context.Background(), p.Name, p.Repository, draft)
			if err != nil {
				t.Fatal(err)
			}
			next := map[string][]byte{}
			for name := range p.files {
				next[name] = after[name]
			}
			raw, _ := json.Marshal(projectTransaction{p.files, next})
			if err := os.WriteFile(filepath.Join(dir, projectJournal), raw, 0600); err != nil {
				t.Fatal(err)
			}
			// Simulate process death after replacing the policy, before manifest update.
			policy := p.manifest.PolicyProfiles[0].RelativePath()
			content := next[policy]
			if conflict {
				content = []byte("external work")
			}
			if err := os.WriteFile(filepath.Join(dir, policy), content, 0600); err != nil {
				t.Fatal(err)
			}
			recovered, err := OpenPolicyProject(dir)
			if conflict {
				if err == nil {
					t.Fatal("overwrote external edit during recovery")
				}
				got, _ := os.ReadFile(filepath.Join(dir, policy))
				if string(got) != "external work" {
					t.Fatal("lost external work")
				}
			} else {
				if err != nil || !reflect.DeepEqual(recovered.Draft, draft) {
					t.Fatalf("recovery failed: %v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, projectJournal)); !os.IsNotExist(err) {
					t.Fatal("journal not cleaned up")
				}
			}
		})
	}
}

func TestProjectLockAndDraftHistory(t *testing.T) {
	dir := fixture(t)
	p, err := OpenPolicyProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, unlock, err := lockProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenPolicyProject(dir); err == nil {
		t.Fatal("ignored editor lock")
	}
	unlock()
	if err := SaveDraftCheckpoint(dir, p.Revision, p.Draft); err != nil {
		t.Fatal(err)
	}
	draft := p.Draft
	draft.Profile = "unfinished"
	if err := SaveDraftCheckpoint(dir, p.Revision, draft); err != nil {
		t.Fatal(err)
	}
	history, err := filepath.Glob(filepath.Join(dir, ".cloudslash-author-draft-*.json"))
	if err != nil || len(history) != 1 {
		t.Fatal("prior checkpoint not preserved")
	}
}
