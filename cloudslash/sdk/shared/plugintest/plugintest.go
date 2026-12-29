// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

// Package plugintest is a conformance kit for provider plugins. Call Run from
// a plugin's own tests to check the rules every plugin must follow, without
// re-writing the same checks: honest metadata, no fake mutation success, a
// well-formed scan stream and prompt cancellation.
package plugintest

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// Options selects which checks Run performs.
type Options struct {
	// RunScan streams a real Scan with ScanConfig and validates the output.
	// Leave it off for plugins whose Scan needs live cloud access.
	RunScan    bool
	ScanConfig map[string]string
	// SkipPreflight skips the PreflightCheck probe for plugins whose preflight
	// calls a cloud API.
	SkipPreflight bool
	// AllowDanglingEdges permits edges whose endpoints were not streamed as
	// nodes (for example edges to resources the plugin does not scan).
	AllowDanglingEdges bool
	// CancelTimeout is how long a cancelled Scan may take to return. Default 5s.
	CancelTimeout time.Duration
}

// Run executes the conformance checks against p and fails t for each problem.
func Run(t *testing.T, p pb.ProviderServer, opts Options) {
	t.Helper()
	for _, problem := range Check(context.Background(), p, opts) {
		t.Error(problem)
	}
}

// Check executes the conformance checks and returns one message per problem. It
// is the engine behind Run and is exported so other harnesses can use it.
func Check(ctx context.Context, p pb.ProviderServer, opts Options) []string {
	var problems []string
	fail := func(area, format string, args ...any) {
		problems = append(problems, area+": "+fmt.Sprintf(format, args...))
	}

	resp, err := p.Handshake(ctx, &pb.HandshakeRequest{CoreVersion: "v2.0.0"})
	switch {
	case err != nil:
		fail("handshake", "%v", err)
	case !resp.GetCompatible():
		fail("handshake", "plugin reports incompatible: %s", resp.GetMessage())
	}

	meta, err := p.GetMetadata(ctx, &pb.GetMetadataRequest{})
	if err != nil {
		fail("metadata", "%v", err)
		meta = &pb.GetMetadataResponse{}
	} else {
		if meta.GetPluginName() == "" || meta.GetProviderName() == "" || meta.GetPluginVersion() == "" {
			fail("metadata", "needs plugin_name, plugin_version and provider_name")
		}
		seen := map[string]bool{}
		hasDiscovery := false
		for _, c := range meta.GetCapabilities() {
			if c.GetName() == "" || c.GetVersion() == "" {
				fail("metadata", "capability needs a name and version: %v", c)
			}
			if seen[c.GetName()] {
				fail("metadata", "duplicate capability %q", c.GetName())
			}
			seen[c.GetName()] = true
			if c.GetName() == "discovery" && c.GetAvailable() {
				hasDiscovery = true
			}
		}
		if !hasDiscovery {
			fail("metadata", `a provider plugin must advertise an available "discovery" capability`)
		}
	}

	if !capabilityAvailable(meta, "quarantine") {
		const sample = "crn:devi:sample:region:svc:type:acct:id"
		qr, qerr := p.ApplyQuarantine(ctx, &pb.QuarantineRequest{Crn: sample})
		if qerr == nil && qr.GetSuccess() {
			fail("quarantine", `ApplyQuarantine reported success but "quarantine" is not advertised as available; unsupported actions must return an error`)
		}
		proof, perr := p.CheckReversibility(ctx, &pb.ReversibilityRequest{Crn: sample})
		if perr == nil && proof.GetSafe() {
			fail("quarantine", "CheckReversibility said Safe without a real reversibility check; return Safe=false until implemented")
		}
	}

	if !opts.SkipPreflight {
		pr, perr := p.PreflightCheck(ctx, &pb.PreflightRequest{})
		switch {
		case perr != nil && status.Code(perr) != codes.Unimplemented:
			fail("preflight", "%v", perr)
		case perr == nil && !pr.GetOk() && strings.TrimSpace(pr.GetError()) == "":
			fail("preflight", "a failing preflight must say what the user should do in Error")
		}
	}

	if !opts.RunScan {
		return problems
	}

	stream := NewScanStream(ctx)
	if err := p.Scan(&pb.ScanRequest{Config: opts.ScanConfig}, stream); err != nil {
		fail("scan", "%v", err)
	}
	problems = append(problems, checkGraph(meta, stream.Nodes(), stream.Edges(), opts.AllowDanglingEdges)...)

	limit := opts.CancelTimeout
	if limit <= 0 {
		limit = 5 * time.Second
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = p.Scan(&pb.ScanRequest{Config: opts.ScanConfig}, NewScanStream(cctx))
	}()
	select {
	case <-done:
	case <-time.After(limit):
		fail("scan-cancellation", "Scan did not return within %s of its context being cancelled", limit)
	}
	return problems
}

func capabilityAvailable(meta *pb.GetMetadataResponse, name string) bool {
	for _, c := range meta.GetCapabilities() {
		if c.GetName() == name && c.GetAvailable() {
			return true
		}
	}
	return false
}

func checkGraph(meta *pb.GetMetadataResponse, nodes []*pb.Node, edges []*pb.Edge, allowDangling bool) []string {
	var problems []string
	fail := func(format string, args ...any) {
		problems = append(problems, "scan: "+fmt.Sprintf(format, args...))
	}
	provider := strings.ToLower(meta.GetProviderName())
	ids := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		parsed, err := crn.Parse(n.GetCrn())
		if err != nil {
			fail("invalid CRN %q: %v", n.GetCrn(), err)
			continue
		}
		if provider != "" && !strings.EqualFold(parsed.SourceName(), provider) {
			fail("CRN %q has provider %q, plugin says %q", n.GetCrn(), parsed.SourceName(), provider)
		}
		if parsed.Account == "current" {
			fail("CRN %q uses a placeholder account; stream the real account so actions can verify it", n.GetCrn())
		}
		if ids[n.GetCrn()] {
			fail("duplicate node %q", n.GetCrn())
		}
		ids[n.GetCrn()] = true
		if c := n.GetCost(); c < 0 || math.IsNaN(c) || math.IsInf(c, 0) {
			fail("node %q has invalid cost %v", n.GetCrn(), c)
		}
		if len(n.GetProperties()) > 0 {
			var props map[string]any
			if err := json.Unmarshal(n.GetProperties(), &props); err != nil {
				fail("node %q properties are not a JSON object: %v", n.GetCrn(), err)
			}
		}
	}
	for _, e := range edges {
		if e.GetSourceCrn() == "" || e.GetTargetCrn() == "" || e.GetRelation() == "" {
			fail("edge needs source, target and relation: %v", e)
			continue
		}
		if !allowDangling && (!ids[e.GetSourceCrn()] || !ids[e.GetTargetCrn()]) {
			fail("edge %s -> %s references a node that was not streamed", e.GetSourceCrn(), e.GetTargetCrn())
		}
	}
	return problems
}
