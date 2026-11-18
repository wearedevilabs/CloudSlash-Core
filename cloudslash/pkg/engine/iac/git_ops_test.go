// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type githubRoundTripFunc func(*http.Request) (*http.Response, error)

func (f githubRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func githubResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestOpenDryRunPRCreatesCommittedDraft(t *testing.T) {
	for _, structured := range []bool{false, true} {
		name := "terraform"
		if structured {
			name = "structured_review"
		}
		t.Run(name, func(t *testing.T) {
			opts := PROptions{Repo: "owner/infra", ResourceCRN: "crn:cloudslash:aws:us-east-1:123:instance/i-123", TerraformCode: "# reviewed Terraform proposal\n", BaseBranch: "release/current", OracleProof: `{"Safe":true}`}
			if structured {
				opts.TerraformCode = ""
				opts.ReviewAction = "quarantine"
			}
			var branch string
			calls := 0
			client := &http.Client{Transport: githubRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Header.Get("Authorization") != "Bearer test-token" {
					t.Fatal("missing authorization")
				}
				if _, ok := req.Context().Deadline(); !ok {
					t.Fatal("request has no deadline")
				}
				switch calls {
				case 1:
					if req.Method != http.MethodGet || req.URL.Path != "/repos/owner/infra/git/ref/heads/release/current" {
						t.Fatalf("unexpected base request: %s %s", req.Method, req.URL.Path)
					}
					return githubResponse(200, `{"object":{"sha":"base-commit","type":"commit"}}`), nil
				case 2:
					var ref struct {
						Ref string
						SHA string
					}
					if err := json.NewDecoder(req.Body).Decode(&ref); err != nil {
						t.Fatal(err)
					}
					if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/git/refs") || ref.SHA != "base-commit" || !strings.HasPrefix(ref.Ref, "refs/heads/cloudslash/proposal-") {
						t.Fatalf("invalid branch creation: %+v", ref)
					}
					branch = strings.TrimPrefix(ref.Ref, "refs/heads/")
					return githubResponse(201, `{}`), nil
				case 3:
					var commit struct {
						Content string
						Branch  string
						Message string
					}
					if err := json.NewDecoder(req.Body).Decode(&commit); err != nil {
						t.Fatal(err)
					}
					if req.Method != http.MethodPut || !strings.Contains(req.URL.Path, "/contents/.cloudslash/proposals/") || commit.Branch != branch || commit.Message == "" {
						t.Fatal("proposal not committed to created branch")
					}
					decoded, err := base64.StdEncoding.DecodeString(commit.Content)
					if err != nil {
						t.Fatal(err)
					}
					if structured {
						var review struct {
							ResourceCRN          string `json:"resource_crn"`
							IntendedAction       string `json:"intended_action"`
							RequiresManualReview bool   `json:"requires_manual_review"`
							ExecutesOnMerge      bool   `json:"executes_on_merge"`
						}
						if err := json.Unmarshal(decoded, &review); err != nil {
							t.Fatal(err)
						}
						if !strings.HasSuffix(req.URL.Path, ".json") || review.ResourceCRN != opts.ResourceCRN || review.IntendedAction != "quarantine" || !review.RequiresManualReview || review.ExecutesOnMerge {
							t.Fatalf("invalid review: %+v", review)
						}
					} else if string(decoded) != opts.TerraformCode || !strings.HasSuffix(req.URL.Path, ".tf.txt") {
						t.Fatal("Terraform proposal changed or executable filename used")
					}
					return githubResponse(201, `{}`), nil
				case 4:
					var pr PRRequest
					if err := json.NewDecoder(req.Body).Decode(&pr); err != nil {
						t.Fatal(err)
					}
					if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/pulls") || !pr.Draft || pr.Head != branch || pr.Base != opts.BaseBranch {
						t.Fatalf("invalid PR: %+v", pr)
					}
					if !strings.Contains(pr.Body, "does not apply it on merge") {
						t.Fatal("missing review-only explanation")
					}
					return githubResponse(201, `{"number":17,"html_url":"https://github.com/owner/infra/pull/17","state":"open"}`), nil
				default:
					t.Fatal("unexpected request")
					return nil, nil
				}
			})}
			got, err := openDryRunPR(opts, "test-token", client)
			if err != nil || got != "https://github.com/owner/infra/pull/17" || calls != 4 {
				t.Fatalf("result=%q calls=%d err=%v", got, calls, err)
			}
		})
	}
}

func TestOpenDryRunPRStopsOnGitHubFailure(t *testing.T) {
	for _, failureAt := range []int{1, 2, 3, 4} {
		calls := 0
		client := &http.Client{Transport: githubRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == failureAt {
				return githubResponse(403, `{"message":"sensitive-code-must-not-leak"}`), nil
			}
			if calls == 1 {
				return githubResponse(200, `{"object":{"sha":"base","type":"commit"}}`), nil
			}
			return githubResponse(201, `{}`), nil
		})}
		got, err := openDryRunPR(PROptions{Repo: "owner/infra", ResourceCRN: "resource", ReviewAction: "quarantine"}, "token", client)
		if got != "" || err == nil || calls != failureAt {
			t.Fatalf("step %d: url=%q calls=%d err=%v", failureAt, got, calls, err)
		}
		if strings.Contains(err.Error(), "sensitive-code") {
			t.Fatal("server body leaked")
		}
		if failureAt >= 3 && !strings.Contains(err.Error(), "retained") {
			t.Fatal("partial creation omitted from error")
		}
	}
}

func TestOpenDryRunPRRejectsInvalidInputsBeforeNetwork(t *testing.T) {
	client := &http.Client{Transport: githubRoundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("invalid input reached network"); return nil, nil })}
	cases := []PROptions{
		{Repo: "https://github.com/owner/repo", ResourceCRN: "resource", ReviewAction: "quarantine"},
		{Repo: "owner/repo", ResourceCRN: "resource", ReviewAction: "quarantine", BaseBranch: "../main"},
		{Repo: "owner/repo", ResourceCRN: "resource", ReviewAction: "quarantine", BaseBranch: "main\n"},
		{Repo: "owner/repo", ResourceCRN: "resource"},
		{Repo: "owner/repo", ResourceCRN: "resource", ReviewAction: "quarantine", TerraformCode: "# proposal"},
		{Repo: "owner/repo", ReviewAction: "quarantine"},
	}
	for _, opts := range cases {
		if _, err := openDryRunPR(opts, "token", client); err == nil {
			t.Fatalf("accepted invalid opts: %+v", opts)
		}
	}
}
