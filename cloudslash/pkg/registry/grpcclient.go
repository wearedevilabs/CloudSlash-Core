// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package registry

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/wearedevilabs/cloudslash-plugin-sdk/manifest"
	regpb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/registryproto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// DefaultRegistryGrpcTarget is the production registry gRPC endpoint.
const DefaultRegistryGrpcTarget = "grpc.cloudslash.dev:443"

// GrpcClient talks to the CloudSlash registry service (cloudslash.registry.v1)
// over native gRPC. The registry indexes plugins hosted in their authors' own
// GitHub repositories; this client handles resolution, update checks, and
// publishing. When no registry is reachable, installs fall back to
// peer-to-peer GitHub resolution.
type GrpcClient struct {
	conn   *grpc.ClientConn
	client regpb.RegistryClient
}

// NewGrpcClient dials the registry service. target "" uses
// DefaultRegistryGrpcTarget; the CLOUDSLASH_REGISTRY_URL environment variable
// overrides the default. TLS is used for non-localhost targets.
func NewGrpcClient(target string) (*GrpcClient, error) {
	if target == "" {
		target = os.Getenv("CLOUDSLASH_REGISTRY_URL")
	}
	if target == "" {
		target = DefaultRegistryGrpcTarget
	}

	var creds credentials.TransportCredentials
	if isLocalTarget(target) {
		creds = insecure.NewCredentials()
	} else {
		creds = credentials.NewTLS(nil)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	//lint:ignore SA1019 intentional blocking dial; grpc.Dial is supported for blocking connects through grpc 1.x
	conn, err := grpc.DialContext(ctx, target,
		grpc.WithTransportCredentials(creds),
		grpc.WithBlock(), //lint:ignore SA1019 intentional blocking dial
	)
	if err != nil {
		return nil, fmt.Errorf("registry: dial %s: %w", target, err)
	}
	return &GrpcClient{conn: conn, client: regpb.NewRegistryClient(conn)}, nil
}

// Close tears down the connection.
func (g *GrpcClient) Close() error {
	if g.conn != nil {
		return g.conn.Close()
	}
	return nil
}

func isLocalTarget(target string) bool {
	for _, prefix := range []string{"localhost:", "127.0.0.1:", "[::1]:"} {
		if len(target) >= len(prefix) && target[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// ResolveForInstall resolves a ref to a concrete manifest for the given
// platform ("os/arch").
func (g *GrpcClient) ResolveForInstall(ref *Ref, platform string) (*manifest.Manifest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	resp, err := g.client.Resolve(ctx, &regpb.ResolveRequest{
		Ref:        ref.Raw,
		Platform:   platform,
		CliVersion: "",
	})
	if err != nil {
		return nil, err
	}
	if resp.Manifest == nil {
		return nil, fmt.Errorf("registry: resolve returned no manifest")
	}
	return protoToManifest(resp.Manifest), nil
}

// CheckUpdates returns available updates for the installed set.
func (g *GrpcClient) CheckUpdates(installed map[string]string) ([]*regpb.CheckUpdatesResponse_Update, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	req := &regpb.CheckUpdatesRequest{}
	for name, version := range installed {
		req.Installed = append(req.Installed, &regpb.CheckUpdatesRequest_Installed{
			Name:    name,
			Version: version,
		})
	}
	resp, err := g.client.CheckUpdates(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Updates, nil
}

// Publish submits a plugin source repository to the registry. token is the
// Horizon session JWT (from `cloudslash login`).
func (g *GrpcClient) Publish(source, expectedVersion, token string) (*regpb.PublishResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	resp, err := g.client.Publish(ctx, &regpb.PublishRequest{
		Source:          source,
		ExpectedVersion: expectedVersion,
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// ReportInstall records an install event (best-effort, drives download counts).
func (g *GrpcClient) ReportInstall(name, version, source string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = g.client.ReportInstall(ctx, &regpb.ReportInstallRequest{
		Name: name, Version: version, Source: source,
	})
}

// protoToManifest converts the wire manifest to the sdk type.
func protoToManifest(pm *regpb.Manifest) *manifest.Manifest {
	m := &manifest.Manifest{
		SchemaVersion:        int(pm.SchemaVersion),
		Name:                 pm.Name,
		Version:              pm.Version,
		Type:                 pm.Type,
		Description:          pm.Description,
		Homepage:             pm.Homepage,
		Tags:                 pm.Tags,
		CloudSlashMinVersion: pm.CloudslashMinVersion,
		Source:               pm.Source,
	}
	if pm.Author != nil {
		m.Author = &manifest.Person{Name: pm.Author.Name, URL: pm.Author.Url}
	}
	for _, a := range pm.Assets {
		m.Assets = append(m.Assets, manifest.Asset{
			Platform:  a.Platform,
			URL:       a.Url,
			SHA256:    a.Sha256,
			SizeBytes: a.SizeBytes,
		})
	}
	return m
}
