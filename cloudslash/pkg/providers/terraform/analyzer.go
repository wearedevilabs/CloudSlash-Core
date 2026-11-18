// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package terraform

import (
	"encoding/json"
	"fmt"
	"io"
)

// AnalysisReport holds results.
type AnalysisReport struct {
	ModulesToDelete   []string          // List of modules to remove.
	ResourcesToDelete []string          // List of resources to remove.
	AddressMap        map[string]string // ID -> TF Address (e.g. "i-123" -> "module.vpc.aws_instance.bastion")
	TotalUnused       int
}

// AnalyzeStream checks unused nodes using a streaming decoder.
// validUnused is a map [CRN.ID] -> true for fast O(1) lookups.
// For extremely high efficiency, this should be a Roaring Bitmap, but for now a map is O(1) vs O(N) scan.
func AnalyzeStream(reader io.Reader, unusedMap map[string]bool) (*AnalysisReport, error) {
	report := &AnalysisReport{
		ModulesToDelete:   []string{},
		ResourcesToDelete: []string{},
		AddressMap:        make(map[string]string),
	}

	moduleTotal := make(map[string]int)
	moduleUnused := make(map[string]int)
	moduleUnusedAddrs := make(map[string][]string)

	dec := json.NewDecoder(reader)

	// Traverse JSON until we find "resources" array
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if key, ok := t.(string); ok && key == "resources" {
			// Found resources. The next token should be logic start of array '['
			t, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if delim, ok := t.(json.Delim); !ok || delim != '[' {
				return nil, fmt.Errorf("expected array start after resources")
			}

			// Iterate array elements
			for dec.More() {
				// Decode one Resource at a time
				var res Resource
				if err := dec.Decode(&res); err != nil {
					return nil, err
				}

				// Process Resource
				if res.Mode != "managed" {
					continue
				}

				addrBase := getAddressBase(res)
				modulePath := getModulePath(res)

				if modulePath != "" {
					countInstances(&res, func() { moduleTotal[modulePath]++ })
				}

				for i, inst := range res.Instances {
					var attrs ParsedAttribute
					if err := json.Unmarshal(inst.Attributes, &attrs); err != nil {
						continue
					}

					// Compute address
					fullAddr := addrBase
					if len(res.Instances) > 1 {
						fullAddr = fmt.Sprintf("%s[%d]", addrBase, i)
					}

					// Populate AddressMap (Critical for Provenance)
					if attrs.ID != "" {
						report.AddressMap[attrs.ID] = fullAddr
					}
					if attrs.ARN != "" {
						report.AddressMap[attrs.ARN] = fullAddr
					}

					isUnused := false
					if attrs.ID != "" && unusedMap[attrs.ID] {
						isUnused = true
					} else if attrs.ARN != "" && unusedMap[attrs.ARN] {
						isUnused = true
					}

					if isUnused {
						if modulePath != "" {
							moduleUnused[modulePath]++
							moduleUnusedAddrs[modulePath] = append(moduleUnusedAddrs[modulePath], fullAddr)
						} else {
							report.ResourcesToDelete = append(report.ResourcesToDelete, fullAddr)
						}
						report.TotalUnused++
					}
				}
			}

			// We consume until end of resources array "]"
			_, _ = dec.Token()
		}
	}

	// Aggregate results (same logic as before)
	for mod, total := range moduleTotal {
		unusedCount := moduleUnused[mod]
		if unusedCount == 0 {
			continue
		}
		if unusedCount == total {
			report.ModulesToDelete = append(report.ModulesToDelete, mod)
		} else {
			report.ResourcesToDelete = append(report.ResourcesToDelete, moduleUnusedAddrs[mod]...)
		}
	}

	return report, nil
}

// Helpers

func getAddressBase(res Resource) string {
	base := fmt.Sprintf("%s.%s", res.Type, res.Name)
	if res.Module != "" {
		return fmt.Sprintf("%s.%s", res.Module, base)
	}
	return base
}

func getModulePath(res Resource) string {
	return res.Module
}

func countInstances(res *Resource, inc func()) {
	for range res.Instances {
		inc()
	}
}
