// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// PRRequest is the JSON body for the GitHub Creates Pull Request API.
type PRRequest struct {
	Title string `json:"title"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`
}

// PRResult is the response from the GitHub API.
type PRResult struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
}

// PROptions contains the inputs needed to generate and open a PR.
type PROptions struct {
	// Context cancels the entire proposal workflow; nil uses a bounded background context.
	Context context.Context

	// GitHub
	Repo          string // e.g. "DrSkyle/cloudslash-infra"
	BaseBranch    string // default "main"
	TerraformCode string // Optional generated Terraform, committed as inert .tf.txt
	// ReviewAction creates a structured .json review proposal when no Terraform
	// source is available. Exactly one of TerraformCode and ReviewAction is required.
	ReviewAction string

	// Enrichment data for the PR body
	ResourceCRN    string
	GitBlameAuthor string
	GitBlameCommit string
	OracleProof    string // Analysis evidence; not a guarantee of safe execution

	Logger *slog.Logger
}

// CreateRemediationBranch creates a new git branch for the fix.
func CreateRemediationBranch(repoPath string) (string, error) {
	branchName := fmt.Sprintf("cloudslash-fix-%d", time.Now().Unix())

	cmd := exec.Command("git", "checkout", "-b", branchName)
	cmd.Dir = repoPath
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git checkout -b failed: %s (%w)", string(out), err)
	}

	return branchName, nil
}

// CommitChanges stages modified files and commits them.
func CommitChanges(repoPath, message string) error {
	addCmd := exec.Command("git", "add", ".")
	addCmd.Dir = repoPath
	if out, err := addCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git add failed: %s (%w)", string(out), err)
	}

	commitCmd := exec.Command("git", "commit", "-m", message)
	commitCmd.Dir = repoPath
	if out, err := commitCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git commit failed: %s (%w)", string(out), err)
	}
	return nil
}

// resolveGitHubToken reads the GitHub token from Viper config first,
// falls back to the GITHUB_TOKEN environment variable.
// Returns empty string if neither is set.
func resolveGitHubToken() string {
	if tok := viper.GetString("github.token"); tok != "" {
		return tok
	}
	return os.Getenv("GITHUB_TOKEN")
}

// OpenDryRunPR commits an inert Terraform or structured review proposal and opens a
// draft pull request. It never modifies the working tree or applies Terraform.
// A token with repository contents and pull-request write access is required.
// Failed later steps leave the branch available for inspection; errors name it.
func OpenDryRunPR(opts PROptions) (string, error) {
	token := strings.TrimSpace(resolveGitHubToken())
	if token == "" {
		return "", fmt.Errorf("git_ops: GitHub token required; configure github.token or GITHUB_TOKEN")
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		// Never forward credentials to a redirect destination or silently change repos.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	return openDryRunPR(opts, token, client)
}

var githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)

func openDryRunPR(opts PROptions, token string, client *http.Client) (string, error) {
	if !githubRepoPattern.MatchString(opts.Repo) || strings.HasSuffix(opts.Repo, "/.") || strings.HasSuffix(opts.Repo, "/..") {
		return "", fmt.Errorf("git_ops: repository must be an explicit owner/name")
	}
	if strings.TrimSpace(opts.ResourceCRN) == "" {
		return "", fmt.Errorf("git_ops: resource CRN is required")
	}
	hasTerraform := strings.TrimSpace(opts.TerraformCode) != ""
	hasReview := strings.TrimSpace(opts.ReviewAction) != ""
	if hasTerraform == hasReview {
		return "", fmt.Errorf("git_ops: provide exactly one Terraform proposal or review action")
	}
	if len(opts.ReviewAction) > 128 {
		return "", fmt.Errorf("git_ops: review action exceeds 128 bytes")
	}
	proposalContent := opts.TerraformCode
	proposalExtension := ".tf.txt"
	if hasReview {
		review := struct {
			SchemaVersion        int    `json:"schema_version"`
			ResourceCRN          string `json:"resource_crn"`
			IntendedAction       string `json:"intended_action"`
			AnalysisEvidence     string `json:"analysis_evidence,omitempty"`
			OwnershipAuthor      string `json:"ownership_author,omitempty"`
			RequiresManualReview bool   `json:"requires_manual_review"`
			ExecutesOnMerge      bool   `json:"executes_on_merge"`
		}{1, opts.ResourceCRN, opts.ReviewAction, opts.OracleProof, opts.GitBlameAuthor, true, false}
		content, err := json.MarshalIndent(review, "", "  ")
		if err != nil {
			return "", fmt.Errorf("git_ops: encode review proposal: %w", err)
		}
		proposalContent = string(content) + "\n"
		proposalExtension = ".json"
	}
	// Keep requests below the GitHub contents API limit, including base64 overhead.
	if len(opts.ResourceCRN) > 8192 || len(opts.GitBlameAuthor) > 8192 || len(opts.GitBlameCommit) > 8192 || len(opts.OracleProof) > 8192 {
		return "", fmt.Errorf("git_ops: proposal metadata exceeds 8 KiB per field")
	}
	if len(opts.TerraformCode) > 512*1024 {
		return "", fmt.Errorf("git_ops: Terraform proposal exceeds 512 KiB")
	}
	if opts.BaseBranch == "" {
		opts.BaseBranch = "main"
	}
	if !validBaseBranch(opts.BaseBranch) {
		return "", fmt.Errorf("git_ops: invalid base branch")
	}
	parent := opts.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	api := "https://api.github.com/repos/" + opts.Repo
	var base struct {
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	if err := githubJSON(ctx, client, token, http.MethodGet, api+"/git/ref/heads/"+url.PathEscape(opts.BaseBranch), nil, &base, http.StatusOK); err != nil {
		return "", fmt.Errorf("git_ops: resolve base branch: %w", err)
	}
	if base.Object.SHA == "" || base.Object.Type != "commit" {
		return "", fmt.Errorf("git_ops: base branch did not resolve to a commit")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("git_ops: generate branch name: %w", err)
	}
	id := hex.EncodeToString(nonce[:])
	branch := "cloudslash/proposal-" + id
	ref := struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	}{"refs/heads/" + branch, base.Object.SHA}
	if err := githubJSON(ctx, client, token, http.MethodPost, api+"/git/refs", ref, nil, http.StatusCreated); err != nil {
		return "", fmt.Errorf("git_ops: create proposal branch %s: %w", branch, err)
	}
	// .tf.txt is deliberately inert: merging must not change Terraform's loaded
	// configuration. A reviewer must integrate and validate it before applying.
	file := ".cloudslash/proposals/" + id + proposalExtension
	commit := struct {
		Message string `json:"message"`
		Content string `json:"content"`
		Branch  string `json:"branch"`
	}{"docs: propose CloudSlash remediation", base64.StdEncoding.EncodeToString([]byte(proposalContent)), branch}
	if err := githubJSON(ctx, client, token, http.MethodPut, api+"/contents/"+file, commit, nil, http.StatusCreated); err != nil {
		return "", fmt.Errorf("git_ops: commit proposal on branch %s (branch retained): %w", branch, err)
	}
	pr := PRRequest{
		Title: "CloudSlash remediation proposal",
		Head:  branch, Base: opts.BaseBranch, Draft: true,
		Body: buildPRBody(opts, branch),
	}
	var result PRResult
	if err := githubJSON(ctx, client, token, http.MethodPost, api+"/pulls", pr, &result, http.StatusCreated); err != nil {
		return "", fmt.Errorf("git_ops: open draft PR for branch %s (proposal retained): %w", branch, err)
	}
	parsed, err := url.Parse(result.HTMLURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" || parsed.User != nil || result.Number <= 0 || result.State != "open" || !strings.EqualFold(parsed.Path, fmt.Sprintf("/%s/pull/%d", opts.Repo, result.Number)) {
		return "", fmt.Errorf("git_ops: GitHub returned an invalid PR result for branch %s; inspect repository before retrying", branch)
	}
	if opts.Logger != nil {
		opts.Logger.Info("GitHub draft remediation proposal created", "url", result.HTMLURL)
	}
	return result.HTMLURL, nil
}

func validBaseBranch(branch string) bool {
	if branch == "@" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.ContainsAny(branch, " ~^:?*[\\") {
		return false
	}
	for _, r := range branch {
		if r < 32 || r == 127 {
			return false
		}
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// githubJSON centralizes deadlines, authentication, response bounds and status
// handling. Error responses deliberately omit server bodies, which may echo code.
func githubJSON(ctx context.Context, client *http.Client, token, method, endpoint string, input, output any, expectedStatus int) error {
	var body []byte
	var err error
	if input != nil {
		body, err = json.Marshal(input)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != expectedStatus {
		return fmt.Errorf("GitHub returned HTTP %d for %s; check repository access, branch protection and API limits", resp.StatusCode, method)
	}
	if output == nil {
		return nil
	}
	const maxResponse = 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return fmt.Errorf("read GitHub response: %w", err)
	}
	if len(data) > maxResponse {
		return fmt.Errorf("GitHub response exceeds 1 MiB")
	}
	if err := json.Unmarshal(data, output); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

// buildPRBody describes a proposal without promising a verified or executed change.
func buildPRBody(opts PROptions, branchName string) string {
	var sb strings.Builder
	sb.WriteString("## CloudSlash remediation proposal\n\n")
	sb.WriteString("> **Draft proposal**: Review the code and independently validate its effects.\n")
	sb.WriteString("> The committed proposal file is inert. CloudSlash does not apply it on merge; repository automation remains under repository owner control.\n\n")
	sb.WriteString("### Affected resource\n\n" + markdownCode(opts.ResourceCRN))
	if opts.GitBlameAuthor != "" {
		sb.WriteString("### Ownership attribution\n\n" + markdownCode(opts.GitBlameAuthor+"\n"+opts.GitBlameCommit))
	}
	if opts.OracleProof != "" {
		sb.WriteString("### Analysis evidence\n\n" + markdownCode(opts.OracleProof))
	}
	if opts.ReviewAction != "" {
		sb.WriteString("### Proposed action (review only)\n\n" + markdownCode(opts.ReviewAction))
		sb.WriteString("Review the structured `.cloudslash/proposals/*.json` record in Files changed. Discovery does not establish Terraform addresses, state ownership, or an executable remediation plan. Produce and independently review a concrete plan before authorizing any change.\n\n")
	} else {
		sb.WriteString("### Proposed Terraform\n\n")
		sb.WriteString("Review the `.cloudslash/proposals/*.tf.txt` file in Files changed. ")
		sb.WriteString("Confirm resource addresses, state ownership, dependencies and provider behavior, then integrate into the correct configuration and review a fresh Terraform plan before applying.\n\n")
	}
	sb.WriteString("Branch: " + markdownCode(branchName))
	return sb.String()
}

func markdownCode(value string) string {
	fence := "```"
	for strings.Contains(value, fence) {
		fence += "`"
	}
	return fence + "\n" + value + "\n" + fence + "\n\n"
}
