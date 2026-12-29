// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package core

import (
	"sort"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
)

// Query is a typed, read-only view over an immutable snapshot and analysis.
type Query struct {
	Snapshot Snapshot
	Analysis Analysis
}

// Resource returns a value copy, including a copy of the mutable byte slices.
func (q Query) Resource(raw string) (Resource, bool) {
	if _, err := crn.Parse(raw); err != nil {
		return Resource{}, false
	}
	for _, resource := range q.Snapshot.Resources {
		if resource.CRN != raw {
			continue
		}
		resource.Properties = append([]byte(nil), resource.Properties...)
		resource.Evidence = append([]string(nil), resource.Evidence...)
		return resource, true
	}
	return Resource{}, false
}

// FindingsFor returns stable, independent finding values for a resource.
func (q Query) FindingsFor(raw string) []Finding {
	var findings []Finding
	for _, finding := range q.Analysis.Findings {
		if finding.CRN != raw {
			continue
		}
		finding.Evidence = append([]string(nil), finding.Evidence...)
		finding.Action = cloneAction(finding.Action)
		findings = append(findings, finding)
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}
