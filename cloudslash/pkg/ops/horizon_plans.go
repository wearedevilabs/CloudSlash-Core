// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	"github.com/DrSkyle/cloudslash/v2/pkg/config"
)

// HorizonPlanSummary describes a signed remediation plan handoff from Horizon SaaS.
type HorizonPlanSummary struct {
	ID             string    `json:"id"`
	Status         string    `json:"status"`
	ExecutionState string    `json:"execution_state"`
	ActionCount    int       `json:"action_count,omitempty"`
	AssigneeID     string    `json:"assignee_id,omitempty"`
	AssigneeName   string    `json:"assignee_name,omitempty"`
	AssignmentNote string    `json:"assignment_note,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at,omitempty"`
	ExecutedAt     time.Time `json:"executed_at,omitempty"`
}

// ListHorizonPlansResult reports the plans returned by Horizon SaaS (or soft auth states).
type ListHorizonPlansResult struct {
	Plans       []HorizonPlanSummary
	StatusCode  int
	NotLoggedIn bool
	Expired     bool
}

// ListHorizonPlans fetches signed remediation plan handoffs from Horizon SaaS
// (GET /v1/plans) using the active ~/.cloudslash/auth.json session.
func ListHorizonPlans(ctx context.Context, apiURL string) (*ListHorizonPlansResult, error) {
	res := &ListHorizonPlansResult{}

	token, err := auth.LoadToken()
	if errors.Is(err, auth.ErrNotLoggedIn) {
		res.NotLoggedIn = true
		return res, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading auth token: %w", err)
	}
	if !auth.IsLoggedIn() {
		res.Expired = true
		return res, nil
	}

	if apiURL == "" {
		apiURL = config.HorizonAPIURL()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/v1/plans", nil)
	if err != nil {
		return nil, fmt.Errorf("building plans request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching Horizon plans: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	res.StatusCode = resp.StatusCode

	switch resp.StatusCode {
	case http.StatusOK:
		var envelope struct {
			Plans []HorizonPlanSummary `json:"plans"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return res, fmt.Errorf("decoding Horizon plans: %w", err)
		}
		res.Plans = envelope.Plans
		return res, nil
	case http.StatusUnauthorized:
		res.Expired = true
		return res, nil
	default:
		return res, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
}
