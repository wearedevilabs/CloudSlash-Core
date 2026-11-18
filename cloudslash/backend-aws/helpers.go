// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"fmt"
	"strings"
)

// ParseS3Target splits an s3://bucket/prefix string into bucket and prefix.
func ParseS3Target(target string) (bucket, prefix string, err error) {
	if !strings.HasPrefix(target, "s3://") {
		return "", "", fmt.Errorf("target %q is not an s3:// URL", target)
	}
	trimmed := strings.TrimPrefix(target, "s3://")
	parts := strings.SplitN(trimmed, "/", 2)
	bucket = parts[0]
	if len(parts) > 1 {
		prefix = parts[1]
	}
	if bucket == "" {
		return "", "", fmt.Errorf("target %q is missing bucket", target)
	}
	return bucket, prefix, nil
}
