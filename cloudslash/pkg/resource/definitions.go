// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package resource

import "time"

// Resource represents a strictly typed infrastructure node.
type Resource interface {
	GetID() string
	GetType() string
}

// BaseResource implements common fields.
type BaseResource struct {
	ID     string
	Type   string
	Region string
	Tags   map[string]string
	Traits []string
}

func (b *BaseResource) GetID() string {
	return b.ID
}

func (b *BaseResource) GetType() string {
	return b.Type
}

func (b *BaseResource) GetTraits() []string {
	return b.Traits
}

// EC2Instance represents an AWS EC2 Instance.
type EC2Instance struct {
	BaseResource
	State        string
	InstanceType string
	LaunchTime   time.Time
	VpcID        string
	SubnetID     string
	ImageID      string // AMI
}
