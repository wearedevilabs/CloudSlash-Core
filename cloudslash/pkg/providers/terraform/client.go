// SPDX-License-Identifier: Apache-2.0
// Copyright 2024-2026 CloudSlash Contributors

package terraform

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// Client runs Terraform.
type Client struct{}

// NewClient creates a new Terraform client.
func NewClient() *Client {
	return &Client{}
}

// IsInstalled checks binary.
func (c *Client) IsInstalled() bool {
	_, err := exec.LookPath("terraform")
	return err == nil
}

// PullState pulls state.
func (c *Client) PullState(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "terraform", "state", "pull")
	// Execute in current directory.

	output, err := cmd.Output()
	if err != nil {
		// If exit code is non-zero, capture stderr in the error if possible
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("terraform state pull failed: %s", string(exitErr.Stderr))
		}
		return nil, err
	}

	return output, nil
}

// StreamState pulls state and returns a stream (stdout).
// This allows processing massive state files without loading them into memory.
func (c *Client) StreamState(ctx context.Context) (io.ReadCloser, error) {
	// No timeout here, effectively? Or long timeout?
	// The caller should manage context cancellation.
	cmd := exec.CommandContext(ctx, "terraform", "state", "pull")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to get stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start terraform state pull: %w", err)
	}

	// We return the Reader. The caller must read until EOF.
	// We also need a way to Wait for the command?
	// Ideally we wrap the Reader. When Read returns EOF, we Wait?
	// Or we use a pipe.
	// For simplicity, returning the Reader is fine, but we might leave a zombie process if we don't Wait.
	// Let's wrap it.
	return &cmdStream{
		cmd:    cmd,
		stdout: stdout,
	}, nil
}

type cmdStream struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
}

func (c *cmdStream) Read(p []byte) (n int, err error) {
	return c.stdout.Read(p)
}

func (c *cmdStream) Close() error {
	_ = c.stdout.Close()
	return c.cmd.Wait()
}
