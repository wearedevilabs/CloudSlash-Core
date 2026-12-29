// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package scaffold

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Client defines the interface for generating completions from an LLM.
type Client interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// Generator scaffolds new provider plugin skeletons from an OpenAPI spec.
type Generator struct {
	Client Client                       // interface for generating completions
	Logger func(status, message string) // calls back to Daemon.AppendLedger
}

// ScaffoldRequest is the payload received from the TUI.
type ScaffoldRequest struct {
	Provider string `json:"provider"`
	SpecPath string `json:"spec_path"`
}

// GenerateProvider orchestrates the scaffolding of a new Provider plugin.
func (g *Generator) GenerateProvider(ctx context.Context, req ScaffoldRequest) error {
	g.Logger("INFO", fmt.Sprintf("Scaffolding provider plugin: %s", req.Provider))

	// 1. Read the OpenAPI Spec
	specData, err := os.ReadFile(req.SpecPath)
	if err != nil {
		g.Logger("ERR", fmt.Sprintf("Failed to read spec at %s: %v", req.SpecPath, err))
		return err
	}

	g.Logger("INFO", "Analyzing OpenAPI specification...")

	// 2. Build scaffold prompt
	prompt := fmt.Sprintf(`Implement a CloudSlash gRPC Provider plugin for the following OpenAPI spec:
Provider Name: %s

The plugin must package in "main" and implement the following interface:
type Provider interface {
	Handshake(ctx context.Context, coreVersion string) (*pb.HandshakeResponse, error)
	Scan(ctx context.Context, config map[string]string) (pb.Provider_ScanClient, error)
	Isolate(ctx context.Context, crn string, properties map[string]string) error
	Purge(ctx context.Context, crn string, properties map[string]string) error
	Recover(ctx context.Context, crn string, deltaStateJson string) error
	PreflightCheck(ctx context.Context) (*pb.PreflightResponse, error)
}

Also include the required boilerplate for serving github.com/hashicorp/go-plugin.

Spec:
%s

Output ONLY the raw Go source code. Do not wrap it in markdown block quotes.`, req.Provider, string(specData))

	// Simulate or call the actual LLM (fallback to stub if no key)
	// For this PoC, if the Client is uninitialized or fails, we will generate a valid stub.
	var generatedCode string
	if g.Client != nil {
		g.Logger("INFO", "Generating provider implementation...")
		resp, err := g.Client.Complete(ctx, prompt)
		if err != nil {
			g.Logger("WARN", fmt.Sprintf("LLM error: %v. Falling back to stub generator.", err))
			generatedCode = g.generateStub(req.Provider)
		} else {
			generatedCode = strings.TrimPrefix(strings.TrimSuffix(resp, "```"), "```go\n")
		}
	} else {
		g.Logger("INFO", "No LLM client configured. Using stub generator.")
		generatedCode = g.generateStub(req.Provider)
	}

	// 3. AST safety review: reject generated code that contains forbidden imports or calls.
	if err := g.sauReview(generatedCode); err != nil {
		g.Logger("ERR", fmt.Sprintf("Safety review failed: %v", err))
		return fmt.Errorf("safety review failed: %w", err)
	}
	g.Logger("INFO", "Safety review passed.")

	// 4. Write out the plugin
	pluginDir := filepath.Join("cmd", fmt.Sprintf("cloudslash-plugin-%s", req.Provider))
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		return err
	}
	mainFile := filepath.Join(pluginDir, "main.go")
	if err := os.WriteFile(mainFile, []byte(generatedCode), 0644); err != nil {
		return err
	}

	g.Logger("INFO", fmt.Sprintf("Plugin source written to %s", mainFile))

	// 5. Compile the new plugin
	g.Logger("INFO", fmt.Sprintf("Compiling binary for %s...", req.Provider))
	outPath := filepath.Join("bin", "plugins", fmt.Sprintf("cloudslash-plugin-%s", req.Provider))

	cmd := exec.CommandContext(ctx, "go", "build", "-o", outPath, "./"+pluginDir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		g.Logger("ERR", fmt.Sprintf("Compilation failed: %s", stderr.String()))
		return fmt.Errorf("compile error: %s", stderr.String())
	}

	g.Logger("INFO", fmt.Sprintf("Plugin built: %s → %s", req.Provider, outPath))
	return nil
}

// sauReview parses the generated code and enforces safety invariants.
// e.g. No `os/exec` allowed in provider plugins to prevent shell-escapes.
func (g *Generator) sauReview(code string) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", code, 0)
	if err != nil {
		return fmt.Errorf("malformed generated Go code: %w", err)
	}

	var safetyErrs []string

	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ImportSpec:
			// Disallow unsafe os execution in providers
			if x.Path.Value == `"os/exec"` || x.Path.Value == `"syscall"` {
				safetyErrs = append(safetyErrs, fmt.Sprintf("unsafe import blocked: %s", x.Path.Value))
			}
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "os" && sel.Sel.Name == "RemoveAll" {
					safetyErrs = append(safetyErrs, "unsafe call blocked: os.RemoveAll is forbidden in Provider context")
				}
			}
		}
		return true
	})

	if len(safetyErrs) > 0 {
		return fmt.Errorf("%s", strings.Join(safetyErrs, "; "))
	}
	return nil
}

func (g *Generator) generateStub(provider string) string {
	return `package main

import (
	context "context"
	fmt "fmt"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/shared"
	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
	"github.com/hashicorp/go-plugin"
)

type Provider struct{
	pb.UnimplementedProviderServer
}

func (p *Provider) Handshake(ctx context.Context, req *pb.HandshakeRequest) (*pb.HandshakeResponse, error) {
	return &pb.HandshakeResponse{Compatible: true, PluginVersion: "1.0.0"}, nil
}

func (p *Provider) Scan(req *pb.ScanRequest, stream pb.Provider_ScanServer) error {
	return fmt.Errorf("unimplemented")
}

func (p *Provider) ApplyQuarantine(ctx context.Context, req *pb.QuarantineRequest) (*pb.QuarantineResponse, error) {
	return &pb.QuarantineResponse{Success: false}, fmt.Errorf("unimplemented")
}

func (p *Provider) CheckReversibility(ctx context.Context, req *pb.ReversibilityRequest) (*pb.ReversibilityProof, error) {
	return &pb.ReversibilityProof{Safe: false, Reason: "unimplemented"}, nil
}

func main() {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: shared.Handshake,
		Plugins: map[string]plugin.Plugin{
			"provider": &shared.ProviderPlugin{
				Impl: &Provider{},
			},
		},
		GRPCServer: plugin.DefaultGRPCServer,
	})
}
`
}
