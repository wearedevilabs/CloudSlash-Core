// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package plugintest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared/crn"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

// goodPlugin follows every rule the kit checks.
type goodPlugin struct {
	pb.UnimplementedProviderServer
}

func (goodPlugin) Handshake(context.Context, *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{Compatible: true, PluginVersion: "1.0.0"}, nil
}

func (goodPlugin) GetMetadata(context.Context, *pb.GetMetadataRequest) (*pb.GetMetadataResponse, error) {
	return &pb.GetMetadataResponse{PluginName: "cloudslash-plugin-demo", PluginVersion: "1.0.0", ProviderName: "demo",
		Capabilities: []*pb.Capability{{Name: "discovery", Version: "1.0.0", Available: true}, {Name: "quarantine", Version: "1.0.0", Available: false}}}, nil
}

func (goodPlugin) ApplyQuarantine(context.Context, *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{}, errors.New("unsupported")
}

func (goodPlugin) CheckReversibility(context.Context, *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{Safe: false, Reason: "unsupported"}, nil
}

func (goodPlugin) Scan(_ *pb.ScanRequest, s pb.Provider_ScanServer) error {
	a := crn.New("demo", "r1", "compute", "vm", "acct-1", "a").String()
	b := crn.New("demo", "r1", "storage", "disk", "acct-1", "b").String()
	if err := s.Send(&pb.ScanResponse{Nodes: []*pb.Node{{Crn: a, Properties: []byte(`{"k":1}`), Cost: 3}, {Crn: b}}}); err != nil {
		return err
	}
	return s.Send(&pb.ScanResponse{Edges: []*pb.Edge{{SourceCrn: a, TargetCrn: b, Relation: "AttachedTo"}}})
}

func TestGoodPluginPasses(t *testing.T) {
	Run(t, goodPlugin{}, Options{RunScan: true})
}

// fakeSuccess mimics the old stubs: it claims quarantine and reversibility
// without doing anything.
type fakeSuccess struct{ goodPlugin }

func (fakeSuccess) ApplyQuarantine(context.Context, *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{Success: true, Manifest: map[string]string{"quarantined": "true"}}, nil
}

func (fakeSuccess) CheckReversibility(context.Context, *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{Safe: true}, nil
}

// badScan emits a malformed graph.
type badScan struct{ goodPlugin }

func (badScan) Scan(_ *pb.ScanRequest, s pb.Provider_ScanServer) error {
	good := crn.New("demo", "r1", "compute", "vm", "acct-1", "a").String()
	placeholder := crn.New("demo", "r1", "compute", "vm", "current", "p").String()
	wrongProvider := crn.New("other", "r1", "compute", "vm", "acct-1", "w").String()
	return s.Send(&pb.ScanResponse{
		Nodes: []*pb.Node{
			{Crn: "not-a-crn"},
			{Crn: good}, {Crn: good},
			{Crn: placeholder},
			{Crn: wrongProvider},
			{Crn: crn.New("demo", "r1", "s", "t", "acct-1", "bad-json").String(), Properties: []byte("{")},
			{Crn: crn.New("demo", "r1", "s", "t", "acct-1", "neg").String(), Cost: -1},
		},
		Edges: []*pb.Edge{{SourceCrn: good, TargetCrn: "crn:devi:demo:r1:s:t:acct-1:missing", Relation: "Uses"}, {SourceCrn: good}},
	})
}

type badPreflight struct{ goodPlugin }

func (badPreflight) PreflightCheck(context.Context, *pb.PreflightRequest) (*pb.PreflightResponse, error) {
	return &pb.PreflightResponse{Ok: false}, nil
}

type unimplementedPreflight struct{ goodPlugin }

func (unimplementedPreflight) PreflightCheck(context.Context, *pb.PreflightRequest) (*pb.PreflightResponse, error) {
	return nil, status.Error(codes.Unimplemented, "no")
}

func problemsText(p []string) string { return strings.Join(p, "\n") }

func TestKitCatchesFakeSuccess(t *testing.T) {
	text := problemsText(Check(context.Background(), fakeSuccess{}, Options{}))
	if !strings.Contains(text, "ApplyQuarantine reported success") || !strings.Contains(text, "CheckReversibility said Safe") {
		t.Fatalf("fake success not detected:\n%s", text)
	}
}

func TestKitCatchesMalformedScan(t *testing.T) {
	text := problemsText(Check(context.Background(), badScan{}, Options{RunScan: true}))
	for _, want := range []string{"invalid CRN", "duplicate node", "placeholder account", "has provider", "not a JSON object", "invalid cost", "was not streamed", "needs source, target and relation"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing problem %q in:\n%s", want, text)
		}
	}
	if strings.Contains(problemsText(Check(context.Background(), badScan{}, Options{RunScan: true, AllowDanglingEdges: true})), "was not streamed") {
		t.Error("AllowDanglingEdges must permit unknown endpoints")
	}
}

func TestKitPreflightRules(t *testing.T) {
	if text := problemsText(Check(context.Background(), badPreflight{}, Options{})); !strings.Contains(text, "preflight") {
		t.Fatalf("empty failing preflight not detected: %s", text)
	}
	if p := Check(context.Background(), unimplementedPreflight{}, Options{}); len(p) != 0 {
		t.Fatalf("Unimplemented preflight must be accepted: %v", p)
	}
	if p := Check(context.Background(), badPreflight{}, Options{SkipPreflight: true}); len(p) != 0 {
		t.Fatalf("SkipPreflight must skip the probe: %v", p)
	}
}
