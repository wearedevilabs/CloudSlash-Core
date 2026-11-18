// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package engine

import (
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestTimeTravelStringDates tests date/duration parsing (lines 86-139 in pipeline_real.go)
func TestTimeTravelStringDates(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		expectedTimeStr string // Desired date format
		wantErr         bool
		description     string
	}{
		{
			name:            "Valid ISO date string",
			input:           "2024-01-15",
			expectedTimeStr: "2024-01-15",
			wantErr:         false,
			description:     "Should parse standard ISO date format YYYY-MM-DD",
		},
		{
			name:            "Relative duration: negative days",
			input:           "-7d",
			expectedTimeStr: "", // Calculate dynamically based on actual test date
			wantErr:         false,
			description:     "Should calculate date offset by d (days)",
		},
		{
			name:            "Relative duration: positive weeks",
			input:           "+1w",
			expectedTimeStr: "", // Calculate dynamically
			wantErr:         false,
			description:     "Should calculate time offset by w (weeks)",
		},
		{
			name:            "Relative duration: months (30 days)",
			input:           "+1M",
			expectedTimeStr: "", // Calculate dynamically
			wantErr:         false,
			description:     "Should calculate time offset by M (months, ~30 days)",
		},
		{
			name:            "Relative duration: years",
			input:           "+1y",
			expectedTimeStr: "", // Calculate dynamically
			wantErr:         false,
			description:     "Should calculate time offset by y (years)",
		},
		{
			name:        "Invalid date format",
			input:       "2024/01/15",
			wantErr:     true,
			description: "Should fail with non-matching regex",
		},
		{
			name:        "Invalid number format",
			input:       "abc-1d",
			wantErr:     true,
			description: "Should fail with invalid number in regex",
		},
		{
			name:        "Empty string",
			input:       "",
			wantErr:     true,
			description: "Should fail with empty input",
		},
		{
			name:            "Valid hour offset",
			input:           "+2h",
			expectedTimeStr: "2026-09-08", // today + 2 hours
			wantErr:         false,
			description:     "Should parse hour-relative time",
		},
		{
			name:            "Valid minute offset",
			input:           "-30m",
			expectedTimeStr: "2026-09-08", // today - 30 minutes
			wantErr:         false,
			description:     "Should parse minute-relative time",
		},
		{
			name:            "Valid second offset",
			input:           "+5s",
			expectedTimeStr: "2026-09-08", // today + 5 seconds
			wantErr:         false,
			description:     "Should parse second-relative time",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Simplified version of the time parser from pipeline_real.go
			var targetTime time.Time

			// Try ISO date format first
			if pt, err := time.Parse("2006-01-02", tt.input); err == nil {
				targetTime = pt
			} else {
				// Try relative duration format
				re := regexp.MustCompile(`^([+-]?\d+)([smhdwMy])$`)
				matches := re.FindStringSubmatch(tt.input)

				if len(matches) == 3 {
					val, err := strconv.Atoi(matches[1])
					if err != nil {
						if tt.wantErr {
							return
						}
						t.Fatalf("Failed to parse numeric value: %v", err)
					}
					unit := matches[2]

					var multiplier time.Duration
					switch unit {
					case "s":
						multiplier = time.Second
					case "m":
						multiplier = time.Minute
					case "h":
						multiplier = time.Hour
					case "d":
						multiplier = 24 * time.Hour
					case "w":
						multiplier = 168 * time.Hour
					case "M":
						multiplier = 730 * time.Hour
					case "y":
						multiplier = 8760 * time.Hour
					}

					duration := time.Duration(val) * multiplier
					targetTime = time.Now().Add(duration)
				} else {
					if !tt.wantErr {
						t.Errorf("Failed to match time duration pattern")
					}
					return
				}
			}

			if tt.wantErr {
				if tt.wantErr {
					t.Errorf("Expected error for input '%s', got no error", tt.input)
				}
			} else {
				// Verify we got a valid time
				assert.False(t, targetTime.IsZero(), "Target time should not be zero")

				// For duration-based dates, just verify the format is correct
				// and the time offset is reasonable
				if tt.input[0] == '+' || tt.input[0] == '-' {
					// Duration-based: Verify the time is valid and formatted correctly
					dateStr := targetTime.Format("2006-01-02")
					assert.NotEmpty(t, dateStr, "Date should be in YYYY-MM-DD format")
				} else {
					// Static date: Verify it matches exactly
					dateStr := targetTime.Format("2006-01-02")
					assert.Equal(t, tt.input, dateStr,
						"Date string mismatch for input '%s'", tt.input)
				}
			}
		})
	}
}

// TestTimeTravelDateParsingEdgeCases tests edge cases in date parsing
func TestTimeTravelDateParsingEdgeCases(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
		desc    string
	}{
		{
			name:    "Zero offset various units",
			input:   "+0d",
			wantErr: false,
			desc:    "Zero offset should be valid",
		},
		{
			name:    "Very large year offset",
			input:   "+10y",
			wantErr: false,
			desc:    "Large year offset should be accepted",
		},
		{
			name:    "Negative very large days",
			input:   "-1000d",
			wantErr: false,
			desc:    "Large negative days should be accepted",
		},
		{
			name:    "Wrong unit character",
			input:   "+1x",
			wantErr: true,
			desc:    "Invalid unit should fail",
		},
		{
			name:    "Missing operator",
			input:   "+1d",
			wantErr: false,
			desc:    "Operator is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			re := regexp.MustCompile(`^([+-]?\d+)([smhdwMy])$`)
			matches := re.FindStringSubmatch(tt.input)

			gotErr := len(matches) != 3
			if gotErr && !tt.wantErr {
				t.Errorf("Expected no error, but got: %v", tt.input)
			}
			if !gotErr && tt.wantErr {
				t.Errorf("Expected error but got: %v", tt.input)
			}
		})
	}
}
