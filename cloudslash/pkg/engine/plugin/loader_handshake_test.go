// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package plugin

import (
	"context"
	"errors"
	"strings"
	"testing"

	pb "github.com/wearedevilabs/cloudslash-plugin-sdk/shared/proto"
)

func TestCheckProviderHandshake(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response *pb.HandshakeResponse
		err      error
		wantErr  string
	}{
		{name: "compatible", response: &pb.HandshakeResponse{Compatible: true, PluginVersion: "v1.0.0"}},
		{name: "incompatible", response: &pb.HandshakeResponse{Message: "requires a newer core"}, wantErr: "requires a newer core"},
		{name: "empty response", wantErr: "empty handshake"},
		{name: "rpc failure", err: errors.New("unavailable"), wantErr: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			err := checkProviderHandshake(context.Background(), func(_ context.Context, coreVersion string) (*pb.HandshakeResponse, error) {
				called = true
				if coreVersion != "v2.3.0" {
					t.Errorf("core version = %q", coreVersion)
				}
				return tc.response, tc.err
			}, "v2.3.0")
			if !called || (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("handshake err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
