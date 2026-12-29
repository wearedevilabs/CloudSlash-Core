package pluginpackage

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/DrSkyle/cloudslash/v2/pkg/fslock"
	"os"
	"path/filepath"
	"strings"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

const projectJournal = ".cloudslash-author-transaction.json"
const projectDraft = ".cloudslash-author-draft.json"

type Project struct {
	Name       string
	Repository string
	Revision   string
	Draft      PolicyDraft
	manifest   *manifest.Manifest
	files      map[string][]byte
}

type projectTransaction struct {
	Before map[string][]byte `json:"before"`
	After  map[string][]byte `json:"after"`
}
type draftCheckpoint struct {
	Revision string      `json:"revision"`
	Draft    PolicyDraft `json:"draft"`
}

// Project operations hold a kernel lock, released even if the process exits.
// Paths are confined with os.Root; existing symlinks cannot escape the project.
func lockProject(dir string) (*os.Root, func(), error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	file, err := root.OpenFile(".cloudslash-author.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	if err = fslock.TryLock(file); err != nil {
		file.Close()
		root.Close()
		return nil, nil, fmt.Errorf("project is being edited; retry after the other operation finishes")
	}
	return root, func() { file.Close(); root.Close() }, nil
}

// atomicProjectFile syncs the new file before replacing its directory entry.
func atomicProjectFile(root *os.Root, path string, raw []byte) error {
	parent := filepath.Dir(path)
	if err := root.MkdirAll(parent, 0755); err != nil {
		return err
	}
	// O_EXCL plus a random basename avoids touching any pre-existing file.
	temp := filepath.Join(parent, ".cloudslash-write-"+rand.Text())
	out, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err = out.Write(raw); err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = root.Rename(temp, path); err != nil {
		return err
	}
	d, err := root.Open(parent)
	if err != nil {
		return err
	}
	defer d.Close()
	return fslock.SyncOpenDir(d)
}

func readProject(dir string) (Project, error) {
	m, err := loadManifest(dir)
	if err != nil {
		return Project{}, err
	}
	if m.Type != "policy-pack" || m.IsBinaryType() || (m.Entrypoints != nil && m.Entrypoints.Hosted != nil) || len(m.PolicyProfiles) == 0 {
		return Project{}, errors.New("editor requires a data-only package with declared policy profiles")
	}
	files := map[string][]byte{}
	names := []string{"plugin.json", SuiteFile}
	for _, descriptor := range m.PolicyProfiles {
		names = append(names, descriptor.RelativePath())
	}
	for _, name := range names {
		limit := int64(maxSuiteBytes)
		if strings.HasPrefix(name, "policies/") {
			limit = manifest.MaxPolicyProfileBytes
		}
		files[name], err = readFile(dir, name, limit)
		if err != nil {
			return Project{}, err
		}
	}
	draft := PolicyDraft{Profile: string(files[m.PolicyProfiles[0].RelativePath()]), Fixtures: string(files[SuiteFile])}
	if len(m.PolicyProfiles) > 1 {
		draft.AdditionalProfiles = map[string]string{}
		for _, descriptor := range m.PolicyProfiles[1:] {
			draft.AdditionalProfiles[descriptor.ID] = string(files[descriptor.RelativePath()])
		}
	}

	raw, _ := json.Marshal(files)
	return Project{Name: m.Name, Repository: strings.TrimPrefix(m.Source, "github:"), Revision: checksum(raw), Draft: draft, manifest: m, files: files}, nil
}

func recoverProject(dir string, root *os.Root) error {
	raw, err := readFile(dir, projectJournal, 128<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var tx projectTransaction
	if err = json.Unmarshal(raw, &tx); err != nil {
		return fmt.Errorf("invalid project recovery journal: %w", err)
	}
	// The journal is data, never authority to write arbitrary paths.
	m, err := manifest.Parse(tx.After["plugin.json"])
	if err != nil {
		return err
	}
	if m.Type != "policy-pack" || m.IsBinaryType() || (m.Entrypoints != nil && m.Entrypoints.Hosted != nil) || len(m.PolicyProfiles) == 0 {
		return errors.New("invalid recovery manifest")
	}
	allowed := map[string]bool{"plugin.json": true, SuiteFile: true}
	for _, descriptor := range m.PolicyProfiles {
		allowed[descriptor.RelativePath()] = true
	}
	if len(tx.After) != len(allowed) || len(tx.Before) != len(allowed) {
		return errors.New("invalid recovery file set")
	}
	for name, next := range tx.After {
		if !allowed[name] {
			return errors.New("invalid recovery path")
		}
		old, ok := tx.Before[name]
		if !ok {
			return errors.New("missing recovery baseline")
		}
		current, err := readFile(dir, name, 4<<20)
		if err != nil {
			return err
		}
		if string(current) != string(old) && string(current) != string(next) {
			return errors.New("project changed during interrupted save; preserve the recovery journal and resolve the conflicting file")
		}
	}
	if _, err := testFiles(context.Background(), m, tx.After); err != nil {
		return fmt.Errorf("invalid recovery policy: %w", err)
	}
	names := []string{}
	for _, descriptor := range m.PolicyProfiles {
		names = append(names, descriptor.RelativePath())
	}
	names = append(names, SuiteFile, "plugin.json")
	for _, name := range names {
		if err := atomicProjectFile(root, name, tx.After[name]); err != nil {
			return err
		}
	}
	if err := root.Remove(projectJournal); err != nil {
		return err
	}
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return fslock.SyncOpenDir(d)
}

func OpenPolicyProject(dir string) (Project, error) {
	root, unlock, err := lockProject(dir)
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	if err := recoverProject(dir, root); err != nil {
		return Project{}, err
	}
	return readProject(dir)
}

// SavePolicyProject commits validated author files, recording a durable recovery
// journal before the first replacement. Interrupted saves roll forward on reopen.
func SavePolicyProject(ctx context.Context, dir, revision string, draft PolicyDraft) (Project, error) {
	root, unlock, err := lockProject(dir)
	if err != nil {
		return Project{}, err
	}
	defer unlock()
	if err := recoverProject(dir, root); err != nil {
		return Project{}, err
	}
	p, err := readProject(dir)
	if err != nil {
		return Project{}, err
	}
	if p.Revision != revision {
		return Project{}, errors.New("project changed outside this editor; reopen before saving")
	}
	next, err := projectDraftFiles(ctx, p, draft)
	if err != nil {
		return Project{}, err
	}
	if err := ctx.Err(); err != nil {
		return Project{}, err
	}
	journal, err := json.Marshal(projectTransaction{p.files, next})
	if err != nil {
		return Project{}, err
	}
	if len(journal) > 128<<20 {
		return Project{}, errors.New("project recovery journal exceeds size limit")
	}
	if err := atomicProjectFile(root, projectJournal, journal); err != nil {
		return Project{}, err
	}
	// Once the journal is durable, finish the short local commit despite cancellation.
	if err := recoverProject(dir, root); err != nil {
		return Project{}, err
	}
	if err := archiveProjectCheckpoint(dir, root); err != nil {
		return Project{}, err
	}
	return readProject(dir)
}

// SaveDraftCheckpoint preserves unfinished/invalid JSON without making it active.
func SaveDraftCheckpoint(dir, revision string, draft PolicyDraft) error {
	if err := validateDraftBounds(draft); err != nil {
		return err
	}
	root, unlock, err := lockProject(dir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := recoverProject(dir, root); err != nil {
		return err
	}
	p, err := readProject(dir)
	if err != nil {
		return err
	}
	if p.Revision != revision {
		return errors.New("project changed outside this editor; draft not overwritten")
	}
	raw, err := json.Marshal(draftCheckpoint{revision, draft})
	if err != nil {
		return err
	}
	if len(raw) > 64<<20 {
		return errors.New("draft checkpoint exceeds size limit")
	}
	if previous, readErr := readFile(dir, projectDraft, 64<<20); readErr == nil {
		if err := atomicProjectFile(root, ".cloudslash-author-draft-"+checksum(previous)+".json", previous); err != nil {
			return err
		}
	} else if !os.IsNotExist(readErr) {
		return readErr
	}
	return atomicProjectFile(root, projectDraft, raw)
}

func LoadDraftCheckpoint(dir, revision string) (PolicyDraft, error) {
	raw, err := readFile(dir, projectDraft, 64<<20)
	if err != nil {
		return PolicyDraft{}, err
	}
	var saved draftCheckpoint
	if err := json.Unmarshal(raw, &saved); err != nil {
		return PolicyDraft{}, err
	}
	if saved.Revision != revision {
		return PolicyDraft{}, errors.New("saved draft belongs to an older project revision")
	}
	if err := validateDraftBounds(saved.Draft); err != nil {
		return PolicyDraft{}, err
	}
	return saved.Draft, nil
}

func ValidateProjectDraft(ctx context.Context, dir string, draft PolicyDraft) error {
	p, err := OpenPolicyProject(dir)
	if err != nil {
		return err
	}
	_, err = projectDraftFiles(ctx, p, draft)
	return err
}

func archiveProjectCheckpoint(dir string, root *os.Root) error {
	raw, err := readFile(dir, projectDraft, 64<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := atomicProjectFile(root, ".cloudslash-author-draft-"+checksum(raw)+".json", raw); err != nil {
		return err
	}
	if err := root.Remove(projectDraft); err != nil {
		return err
	}
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return fslock.SyncOpenDir(d)
}
