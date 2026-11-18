package planexec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryRejectsMissingRecordDelimiter(t *testing.T) {
	_, _, plan, _ := signedFixture(t)
	store := &FileStore{Dir: filepath.Join(t.TempDir(), "journal")}
	journal, err := store.Begin(plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Dir, strings.TrimPrefix(plan.Digest, "sha256:")+".jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw[:len(raw)-1], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(plan.Digest); err == nil {
		t.Fatal("accepted unterminated record")
	}
	resumed, _, err := store.resume(plan.Digest)
	if resumed != nil {
		resumed.Close()
	}
	if err == nil {
		t.Fatal("resumed unterminated journal")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(raw[:len(raw)-1]) {
		t.Fatal("recovery modified damaged journal")
	}
}
