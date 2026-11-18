// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"fmt"
	"strings"
)

// Ref is a parsed plugin install reference.
//
// Accepted forms (npm-style):
//
//	aws                        -> registry index, latest version
//	aws@2.1.0                  -> registry index, exact version
//	aws@^2.0.0                 -> registry index, semver range
//	github:owner/repo          -> peer-to-peer, HEAD of default branch
//	github:owner/repo@v2.1.0   -> peer-to-peer, pinned ref (tag/branch/sha)
type Ref struct {
	// Raw is the original string.
	Raw string
	// Name is the registry slug ("aws") for registry refs, or "owner/repo"
	// for GitHub refs.
	Name string
	// Version is the version constraint ("" = latest) for registry refs.
	Version string
	// GitHub is true for peer-to-peer refs (github: scheme).
	GitHub bool
	// Owner and Repo are set for GitHub refs.
	Owner string
	Repo  string
	// GitRef is the pinned git ref for GitHub refs ("" = default branch).
	GitRef string
}

// ParseRef parses an install reference.
func ParseRef(s string) (*Ref, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("registry: empty ref")
	}

	if strings.HasPrefix(s, "github:") {
		rest := strings.TrimPrefix(s, "github:")
		gitRef := ""
		if i := strings.Index(rest, "@"); i >= 0 {
			gitRef = rest[i+1:]
			rest = rest[:i]
		}
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("registry: invalid github ref %q (want github:owner/repo[@ref])", s)
		}
		return &Ref{
			Raw:    s,
			Name:   rest,
			GitHub: true,
			Owner:  parts[0],
			Repo:   parts[1],
			GitRef: gitRef,
		}, nil
	}

	if strings.Contains(s, "/") || strings.Contains(s, ":") {
		return nil, fmt.Errorf("registry: invalid ref %q (want <name>[@version] or github:owner/repo[@ref])", s)
	}

	name := s
	version := ""
	if i := strings.Index(s, "@"); i >= 0 {
		name = s[:i]
		version = s[i+1:]
		if version == "" {
			return nil, fmt.Errorf("registry: ref %q has empty version after '@'", s)
		}
	}
	if name == "" {
		return nil, fmt.Errorf("registry: ref %q has empty name", s)
	}
	return &Ref{Raw: s, Name: name, Version: version}, nil
}

// GitHubBase returns the raw content base URL for the ref's repository
// ("https://raw.githubusercontent.com/owner/repo/<ref>").
func (r *Ref) GitHubBase() string {
	ref := r.GitRef
	if ref == "" {
		ref = "HEAD"
	}
	return "https://raw.githubusercontent.com/" + r.Owner + "/" + r.Repo + "/" + ref
}
