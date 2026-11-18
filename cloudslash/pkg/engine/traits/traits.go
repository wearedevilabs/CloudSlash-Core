// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package traits

const (
	// Compute Traits
	TraitCompute    = "trait:compute"
	TraitServerless = "trait:compute:serverless"
	TraitContainer  = "trait:compute:container"

	// Storage Traits
	TraitStorage       = "trait:storage"
	TraitBlockStorage  = "trait:storage:block"  // EBS, PD, ManagedDisk
	TraitObjectStorage = "trait:storage:object" // S3, GCS, Blob

	// Network Traits
	TraitNetwork       = "trait:network"
	TraitNetworkPublic = "trait:network:public" // EIP, Public LB
	TraitVPC           = "trait:network:vpc"

	// Identity Traits
	TraitIdentity   = "trait:identity"
	TraitPermission = "trait:identity:permission"

	// Financial Traits
	TraitBillable = "trait:billable"
)
