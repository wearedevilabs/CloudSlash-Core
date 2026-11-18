// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package iac

// TypeMapping defines a complete cross-cloud resource translation for one
// AWS resource type. It is the Attribute Translation Matrix entry.
type TypeMapping struct {
	TargetType string                 // target TF resource type (e.g. google_compute_instance)
	AttrMap    map[string]string      // src_attr → dst_attr renames
	DropAttrs  []string               // AWS-specific attributes that have no GCP equivalent
	Defaults   map[string]interface{} // attributes to inject when absent from src
}

// CloudMap is the Attribute Translation Matrix keyed by AWS source resource type.
// Each entry specifies the exact attribute-level translation — not just a name swap.
var CloudMap = map[string]TypeMapping{
	"aws_instance": {
		TargetType: "google_compute_instance",
		AttrMap: map[string]string{
			"instance_type": "machine_type",
			"ami":           "image",
			"subnet_id":     "subnetwork",
			"tags":          "labels",
		},
		// AWS IAM and networking constructs that have no GCP direct equivalent.
		DropAttrs: []string{
			"iam_instance_profile",
			"key_name",
			"vpc_security_group_ids",
			"security_groups",
			"associate_public_ip_address",
			"source_dest_check",
			"user_data_base64",
		},
		Defaults: map[string]interface{}{
			"zone": "${var.zone}",
		},
	},

	"aws_s3_bucket": {
		TargetType: "google_storage_bucket",
		AttrMap: map[string]string{
			"bucket":        "name",
			"region":        "location",
			"tags":          "labels",
			"force_destroy": "force_destroy",
			"versioning":    "versioning",
		},
		DropAttrs: []string{
			"acl",
			"policy",
			"request_payer",
			"hosted_zone_id",
			"website_domain",
		},
	},

	"aws_rds_instance": {
		TargetType: "google_sql_database_instance",
		AttrMap: map[string]string{
			"instance_class":    "tier",
			"engine":            "database_version",
			"identifier":        "name",
			"username":          "root_password", // closest semantic equivalent
			"allocated_storage": "disk_size",
		},
		DropAttrs: []string{
			"db_subnet_group_name",
			"vpc_security_group_ids",
			"multi_az",
			"publicly_accessible",
			"apply_immediately",
			"skip_final_snapshot",
			"final_snapshot_identifier",
		},
		Defaults: map[string]interface{}{
			"region": "${var.region}",
		},
	},

	"aws_vpc": {
		TargetType: "google_compute_network",
		AttrMap: map[string]string{
			"tags": "labels",
		},
		// VPC CIDR is managed at the subnet level in GCP — drop from network resource.
		DropAttrs: []string{
			"cidr_block",
			"enable_dns_hostnames",
			"enable_dns_support",
			"instance_tenancy",
		},
		Defaults: map[string]interface{}{
			"auto_create_subnetworks": false,
		},
	},

	"aws_subnet": {
		TargetType: "google_compute_subnetwork",
		AttrMap: map[string]string{
			"cidr_block":        "ip_cidr_range",
			"vpc_id":            "network",
			"availability_zone": "region",
			"tags":              "labels",
		},
		DropAttrs: []string{
			"map_public_ip_on_launch",
			"assign_ipv6_address_on_creation",
		},
	},

	"aws_security_group": {
		TargetType: "google_compute_firewall",
		AttrMap: map[string]string{
			"name":        "name",
			"description": "description",
			"vpc_id":      "network",
			"tags":        "labels",
		},
		DropAttrs: []string{
			"ingress", // GCP uses separate allow/deny blocks — manual translation needed
			"egress",
			"revoke_rules_on_delete",
		},
		Defaults: map[string]interface{}{
			"# NOTE": "Rewrite ingress/egress rules as google_compute_firewall allow blocks",
		},
	},
}
