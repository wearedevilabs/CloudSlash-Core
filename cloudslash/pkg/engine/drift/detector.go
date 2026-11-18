// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package drift

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/graph"
)

// Detector handles drift detection by comparing current graph against stored baselines
type Detector struct {
	Storage *BaselineStorage
	Region  string
	Account string
	Hash    string
}

// NewDetector creates a new drift detector
func NewDetector(storage *BaselineStorage, region, account, hash string) *Detector {
	return &Detector{
		Storage: storage,
		Region:  region,
		Account: account,
		Hash:    hash,
	}
}

func createDriftItem(comp *ResourceComparisonResult, fp *ResourceFingerprint, current *ResourceFingerprint, driftType DriftType) DriftItem {
	item := DriftItem{
		Type:     driftType,
		Severity: comp.Severity,
		Message:  comp.Message,
		Changes:  comp.Differences,
	}
	if fp != nil {
		item.CRN = fp.ResourceID
		item.ResourceID = fp.ResourceID
		item.ResourceType = fp.ResourceType
	} else if current != nil {
		item.CRN = current.ResourceID
		item.ResourceID = current.ResourceID
		item.ResourceType = current.ResourceType
	}
	return item
}

// DetectDrift compares the live graph against the most recent baseline
func (d *Detector) DetectDrift(g *graph.Graph) (*DriftReport, error) {
	report := &DriftReport{
		Timestamp: time.Now(),
		Items:     []DriftItem{},
	}

	baselines, err := d.Storage.ListBaselines()
	if err != nil || len(baselines) == 0 {
		return report, nil
	}

	latest := baselines[0]
	report.BaselineID = latest.ID

	currentFPs := make(map[string]ResourceFingerprint)
	for n := range g.GetNodes() {
		fp := GenerateFingerprint(n, d.Region, d.Account)
		// Index by ID or CRN string
		currentFPs[n.CRN.ID] = fp
	}

	// Match by resource ID
	baselineByResID := make(map[string]ResourceFingerprint)
	for _, bfp := range latest.Fingerprints {
		baselineByResID[bfp.ResourceID] = bfp
	}

	// Match by resource ID first
	matchedCurrent := make(map[string]bool)
	matchedBaseline := make(map[string]bool)

	for bID, bfp := range baselineByResID {
		if cfp, exists := currentFPs[bID]; exists {
			matchedBaseline[bID] = true
			matchedCurrent[bID] = true
			comp := CompareResources(&cfp, &bfp)
			if !comp.Match {
				item := createDriftItem(comp, &bfp, &cfp, comp.Type)
				report.Items = append(report.Items, item)
			}
		}
	}

	// For unmatched, if resource type matches, pair them up
	for bID, bfp := range baselineByResID {
		if matchedBaseline[bID] {
			continue
		}
		for cID, cfp := range currentFPs {
			if matchedCurrent[cID] {
				continue
			}
			if cfp.ResourceType == bfp.ResourceType {
				matchedBaseline[bID] = true
				matchedCurrent[cID] = true
				comp := CompareResources(&cfp, &bfp)
				if !comp.Match {
					item := createDriftItem(comp, &bfp, &cfp, comp.Type)
					report.Items = append(report.Items, item)
				}
				break
			}
		}
	}

	// Unmatched baselines are removed
	for bID, bfp := range baselineByResID {
		if !matchedBaseline[bID] {
			report.Items = append(report.Items, DriftItem{
				Type:         DriftRemoved,
				CRN:          bID,
				ResourceID:   bID,
				ResourceType: bfp.ResourceType,
				Severity:     SeverityMedium,
				Message:      "Resource removed from infrastructure",
			})
		}
	}

	// Unmatched currents are added
	for cID, cfp := range currentFPs {
		if !matchedCurrent[cID] {
			report.Items = append(report.Items, DriftItem{
				Type:         DriftAdded,
				CRN:          cID,
				ResourceID:   cID,
				ResourceType: cfp.ResourceType,
				Severity:     SeverityLow,
				Message:      "New resource added",
			})
		}
	}

	report.TotalDrifts = len(report.Items)
	report.HadDrift = report.TotalDrifts > 0
	for _, item := range report.Items {
		if item.Severity == SeverityHigh {
			report.HighCount++
		}
	}

	return report, nil
}

// UpdateBaseline creates and saves a new baseline from current graph
func (d *Detector) UpdateBaseline(g *graph.Graph) (*Baseline, error) {
	nodes := g.GetNodes()
	fps := make(map[string]ResourceFingerprint)
	for n := range nodes {
		fp := GenerateFingerprint(n, d.Region, d.Account)
		fps[fp.ResourceID] = fp
	}

	baseline := &Baseline{
		ID:            fmt.Sprintf("baseline-%d", time.Now().Unix()),
		Timestamp:     time.Now(),
		Region:        d.Region,
		ResourceCount: len(fps),
		ConfigHash:    d.Hash,
		Fingerprints:  fps,
	}

	if err := d.Storage.SaveBaseline(baseline); err != nil {
		return nil, err
	}
	return baseline, nil
}

// FormatTable formats drift report for terminal display
func FormatTable(report *DriftReport) string {
	if !report.HadDrift {
		return "No infrastructure drift detected\n"
	}
	var sb strings.Builder
	sb.WriteString("DRIFT SCAN REPORT\n")
	sb.WriteString(fmt.Sprintf("Baseline: %s\n", report.BaselineID))
	sb.WriteString(fmt.Sprintf("Drift Detected: %t\n", report.HadDrift))
	sb.WriteString(fmt.Sprintf("Total Changes: %d\n\n", report.TotalDrifts))

	for _, item := range report.Items {
		typeLabel := classify(string(item.Type))
		sevLabel := severity(string(item.Severity))
		sb.WriteString(fmt.Sprintf("%s %s %s (%s): %s\n", sevLabel, typeLabel, item.CRN, item.ResourceType, item.Message))
	}
	return sb.String()
}

// FormatJSON serializes drift report to JSON string
func FormatJSON(report *DriftReport) (string, error) {
	bytes, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

func classify(typeStr string) string {
	switch typeStr {
	case "ADDED":
		return "[NEW     ]"
	case "REMOVED":
		return "[REMOVED  ]"
	case "MODIFIED":
		return "[MODIFIED ]"
	default:
		return "[?        ]"
	}
}

func severity(sev string) string {
	switch sev {
	case "HIGH", "CRITICAL":
		return "⚠️ "
	case "MEDIUM":
		return "🔍 "
	default:
		return "✓ "
	}
}

// ReportCriticalDrift returns true if the drift report contains any critical or high severity drift items.
func ReportCriticalDrift(report *DriftReport) bool {
	if report == nil {
		return false
	}
	for _, item := range report.Items {
		if strings.EqualFold(string(item.Severity), "CRITICAL") || strings.EqualFold(string(item.Severity), "HIGH") {
			return true
		}
	}
	return false
}
