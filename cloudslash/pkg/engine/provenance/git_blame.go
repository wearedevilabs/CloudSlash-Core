// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package provenance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
)

// BlameInfo holds line attribution data.
type BlameInfo struct {
	Author  string
	Email   string
	Date    time.Time
	Hash    string
	Message string
}

// findRepoRoot walks up from a file path until it finds the nearest .git
// directory, returning that repository's working root. Used to compute the
// repo-relative path required by git.Blame.
func findRepoRoot(path string) (string, error) {
	dir := filepath.Dir(path)
	for {
		if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no git repository found for %s", path)
		}
		dir = parent
	}
}

// Engine extension to hold repo cache if we wanted.
// For now, we open repo per call but it's much faster than shell out.
// Ideally usage: NewEngine should open repo once.

// GetBlame retrieves attribution data using go-git (In-Memory).
func GetBlame(ctx context.Context, filePath string, startLine, endLine int) (*BlameInfo, error) {
	// 1. Open Repository
	// Note: We assume filePath is absolute or relative to CWD.
	// We need to find the repo root.
	// For simplicity, we assume CWD is repo root or we walk up.
	// go-git's PlainOpen finds repo.

	// This is slightly inefficient if we open repo every time.
	// But `go-git` is faster than `exec`.

	// TODO: Pass repo object from Engine

	repo, err := git.PlainOpenWithOptions(filepath.Dir(filePath), &git.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return nil, fmt.Errorf("failed to open git repo: %w", err)
	}

	// 2. Get HEAD
	ref, err := repo.Head()
	if err != nil {
		return nil, fmt.Errorf("failed to get HEAD: %w", err)
	}

	// 3. Get Commit Object
	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return nil, fmt.Errorf("failed to get commit: %w", err)
	}

	// 4. Blame File
	repoRoot, err := findRepoRoot(filePath)
	if err != nil {
		return nil, err
	}
	relPath, err := filepath.Rel(repoRoot, filePath)
	if err != nil {
		relPath = filepath.Base(filePath)
	}

	// go-git addresses tree entries with forward slashes on every platform.
	relPath = filepath.ToSlash(relPath)
	blameResult, err := git.Blame(commit, relPath)
	if err != nil {
		return nil, fmt.Errorf("git blame failed for %s: %w", relPath, err)
	}

	// 5. Find line
	// BlameResult.Lines is a slice where index i corresponds to line i+1
	if startLine < 1 || startLine > len(blameResult.Lines) {
		return nil, fmt.Errorf("line %d out of range (total %d)", startLine, len(blameResult.Lines))
	}

	targetLine := blameResult.Lines[startLine-1]

	// 6. Resolve Commit for that line
	lineCommit, err := repo.CommitObject(targetLine.Hash)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve line commit: %w", err)
	}

	return &BlameInfo{
		Author:  targetLine.Author,
		Email:   targetLine.Author, // go-git Line doesn't separate email in struct simple, usually Author is email string? No, Author is string.
		Date:    targetLine.Date,
		Hash:    targetLine.Hash.String(),
		Message: strings.TrimSpace(lineCommit.Message),
	}, nil
}
