// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package permissions renders least-privilege cloud IAM policies from the
// action declarations shipped in plugin manifests. It is core-agnostic: the
// action strings are opaque data and the renderer emits policy documents
// without importing any provider SDK.
package permissions

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Statement is a single rendered policy statement.
type Statement struct {
	Sid      string   `json:"Sid,omitempty"`
	Effect   string   `json:"Effect"`
	Action   []string `json:"Action"`
	Resource string   `json:"Resource"`
}

// Policy is a least-privilege IAM policy document (AWS JSON shape).
type Policy struct {
	Version   string      `json:"Version"`
	Statement []Statement `json:"Statement"`
}

const policyVersion = "2012-10-17"

// RenderAWS builds a least-privilege AWS IAM policy from read-only and
// destructive actions, emitting separate statements so security teams can bind
// them to distinct roles.
func RenderAWS(read, mutate []string) Policy {
	p := Policy{Version: policyVersion}
	if len(read) > 0 {
		p.Statement = append(p.Statement, Statement{
			Sid:      "CloudSlashReadOnly",
			Effect:   "Allow",
			Action:   dedupe(read),
			Resource: "*",
		})
	}
	if len(mutate) > 0 {
		p.Statement = append(p.Statement, Statement{
			Sid:      "CloudSlashRemediation",
			Effect:   "Allow",
			Action:   dedupe(mutate),
			Resource: "*",
		})
	}
	return p
}

// RenderAWSJSON returns the AWS policy as indented JSON.
func RenderAWSJSON(read, mutate []string) ([]byte, error) {
	return json.MarshalIndent(RenderAWS(read, mutate), "", "  ")
}

// RenderAWSTerraform returns an equivalent Terraform aws_iam_policy_document
// data source block.
func RenderAWSTerraform(read, mutate []string) string {
	var sb strings.Builder
	sb.WriteString("data \"aws_iam_policy_document\" \"cloudslash\" {\n")
	writeTerraformStatement(&sb, read)
	writeTerraformStatement(&sb, mutate)
	sb.WriteString("}\n")
	return sb.String()
}

func writeTerraformStatement(sb *strings.Builder, actions []string) {
	if len(actions) == 0 {
		return
	}
	sb.WriteString("  statement {\n")
	sb.WriteString("    effect = \"Allow\"\n")
	sb.WriteString("    actions = [\n")
	for _, a := range dedupe(actions) {
		fmt.Fprintf(sb, "      %q,\n", a)
	}
	sb.WriteString("    ]\n")
	sb.WriteString("    resources = [\"*\"]\n")
	sb.WriteString("  }\n")
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}
