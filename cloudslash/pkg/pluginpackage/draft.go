package pluginpackage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
)

// PolicyDraft contains editable data only. Authors and AI assistants cannot
// change the package's permissions, entrypoints, or distribution contract here.
type PolicyDraft struct {
	Profile            string            `json:"profile"`
	Fixtures           string            `json:"fixtures"`
	AdditionalProfiles map[string]string `json:"additional_profiles,omitempty"`
}

func NewPolicyDraft(name, repository string) (PolicyDraft, error) {
	files, err := policyFiles(name, repository)
	if err != nil {
		return PolicyDraft{}, err
	}
	return PolicyDraft{Profile: string(files["policies/review.json"]), Fixtures: string(files[SuiteFile])}, nil
}

func draftFiles(ctx context.Context, name, repository string, draft PolicyDraft) (map[string][]byte, error) {
	if err := validateDraftBounds(draft); err != nil || len(draft.AdditionalProfiles) != 0 {
		return nil, fmt.Errorf("draft exceeds policy or fixture size limit")
	}
	files, err := policyFiles(name, repository)
	if err != nil {
		return nil, err
	}
	var m manifest.Manifest
	if err := json.Unmarshal(files["plugin.json"], &m); err != nil {
		return nil, err
	}
	files["policies/review.json"] = []byte(draft.Profile)
	files[SuiteFile] = []byte(draft.Fixtures)
	m.PolicyProfiles[0].SHA256 = checksum([]byte(draft.Profile))
	if _, err := testFiles(ctx, &m, files); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(&m, "", "  ")
	if err != nil {
		return nil, err
	}
	files["plugin.json"] = append(raw, '\n')
	if repository == "" {
		delete(files, "plugin.json")
		delete(files, "README.md")
		delete(files, ".gitignore")
	}
	return files, nil
}

func ValidatePolicyDraft(ctx context.Context, name, repository string, draft PolicyDraft) error {
	_, err := draftFiles(ctx, name, repository, draft)
	return err
}

// ExportPolicyDraft returns the same validated source files used by CLI and TUI
// creation. Adapters may archive these bytes; they do not construct manifests.
func ExportPolicyDraft(ctx context.Context, name, repository string, draft PolicyDraft) (map[string][]byte, error) {
	return draftFiles(ctx, name, repository, draft)
}

// CreatePolicyDraft validates before saving a new author project. Existing
// directories are never replaced, and invalid drafts remain in the editor.
func CreatePolicyDraft(ctx context.Context, dir, name, repository string, draft PolicyDraft) error {
	if repository == "" {
		return fmt.Errorf("repository is required to create a portable package")
	}
	files, err := draftFiles(ctx, name, repository, draft)
	if err != nil {
		return err
	}
	return writeNewDirectory(ctx, dir, files)
}

func validateDraftBounds(draft PolicyDraft) error {
	if len(draft.Profile) > manifest.MaxPolicyProfileBytes || len(draft.Fixtures) > maxSuiteBytes || len(draft.AdditionalProfiles) >= manifest.MaxPolicyProfiles {
		return fmt.Errorf("draft exceeds profile, fixture, or profile-count limit")
	}
	for id, raw := range draft.AdditionalProfiles {
		if !manifest.ValidPackageName(id) || len(raw) > manifest.MaxPolicyProfileBytes {
			return fmt.Errorf("invalid or oversized additional profile %q", id)
		}
	}
	return nil
}

// projectDraftFiles preserves manifest authority and requires every declared
// profile exactly once. Drafts cannot add/remove profiles or change permissions.
func projectDraftFiles(ctx context.Context, p Project, draft PolicyDraft) (map[string][]byte, error) {
	if err := validateDraftBounds(draft); err != nil {
		return nil, err
	}
	m := *p.manifest
	m.PolicyProfiles = append([]manifest.PolicyProfile{}, m.PolicyProfiles...)
	if len(draft.AdditionalProfiles) != len(m.PolicyProfiles)-1 {
		return nil, fmt.Errorf("draft must contain every declared profile exactly once")
	}
	files := map[string][]byte{SuiteFile: []byte(draft.Fixtures)}
	for i := range m.PolicyProfiles {
		descriptor := &m.PolicyProfiles[i]
		raw := draft.Profile
		if i > 0 {
			var ok bool
			raw, ok = draft.AdditionalProfiles[descriptor.ID]
			if !ok {
				return nil, fmt.Errorf("missing declared profile %q", descriptor.ID)
			}
		}
		descriptor.SHA256 = checksum([]byte(raw))
		files[descriptor.RelativePath()] = []byte(raw)
	}
	m.Signature = ""
	if _, err := testFiles(ctx, &m, files); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(&m, "", "  ")
	if err != nil {
		return nil, err
	}
	files["plugin.json"] = append(raw, '\n')
	return files, nil
}
