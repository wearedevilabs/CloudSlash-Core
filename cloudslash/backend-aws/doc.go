// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package awsbackend provides AWS implementations of the CloudSlash core
// storage seams: S3-backed state storage and artifact upload, and
// DynamoDB-backed distributed locking and saga intent storage.
//
// This is a companion module, deliberately kept out of the default core
// build so that the core binary carries no cloud SDK dependencies. Wire it
// in by building the CLI with `-tags awsbackend` (see
// pkg/engine/backend_aws.go in the core repository).
package awsbackend
