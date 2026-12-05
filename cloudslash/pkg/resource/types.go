// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package resource

// Canonical resource-type identifiers used across the engine.
//
// These provider-neutral names are the single vocabulary the core switches on.
// Provider-specific renderings (e.g. AWS CloudFormation strings) live in
// pkg/resources so the core stays decoupled from any one cloud's naming.
const (
	ComputeInstance     = "resource:compute/instance"
	BlockStorageVolume  = "resource:block-storage/volume"
	ObjectStorageBucket = "resource:object-storage/bucket"
	ManagedDatabase     = "resource:database/instance"
	ServerlessFunction  = "resource:compute/function"
	LoadBalancer        = "resource:network/load-balancer"
	NetworkGateway      = "resource:network/gateway"
	NetworkAddress      = "resource:network/address"
	ContainerCluster    = "resource:container/cluster"
	ContainerService    = "resource:container/service"
	Image               = "resource:compute/image"
	Snapshot            = "resource:block-storage/snapshot"
	IdentityRole        = "resource:identity/role"
	IdentityUser        = "resource:identity/user"
	NoSQLTable          = "resource:database/nosql-table"
	Repository          = "resource:artifact/repository"
	LogGroup            = "resource:observability/log-group"
	VirtualNetwork      = "resource:network/vpc"
	SecurityGroup       = "resource:network/security-group"
	Subnet              = "resource:network/subnet"
	RouteTable          = "resource:network/route-table"
	InternetGateway     = "resource:network/internet-gateway"
)

// Legacy aliases preserved for callers that haven't moved to the neutral
// vocabulary. New code should use the canonical constants above.
const (
	TypeEC2Instance        = ComputeInstance
	TypeEC2Volume          = BlockStorageVolume
	TypeEC2VPC             = VirtualNetwork
	TypeEC2SecurityGroup   = SecurityGroup
	TypeEC2Subnet          = Subnet
	TypeEC2NatGateway      = NetworkGateway
	TypeEC2EIP             = NetworkAddress
	TypeEC2RouteTable      = RouteTable
	TypeEC2InternetGateway = InternetGateway

	TypeLambdaFunction = ServerlessFunction
	TypeS3Bucket       = ObjectStorageBucket
	TypeRDSInstance    = ManagedDatabase
	TypeRDSSnapshot    = Snapshot
	TypeDynamoDBTable  = NoSQLTable
	TypeIAMRole        = IdentityRole
	TypeIAMUser        = IdentityUser
	TypeECRRepository  = Repository
	TypeECSCluster     = ContainerCluster
	TypeECSService     = ContainerService
	TypeEBSSnapshot    = Snapshot
	TypeLoadBalancer   = LoadBalancer
)

// ProviderTypes maps each canonical resource type to provider-specific
// renderings. The "aws" entry preserves the original CloudFormation strings
// so the engine's JSON output and existing callers remain unchanged.
var ProviderTypes = map[string]map[string]string{
	"aws": {
		ComputeInstance:     "AWS::EC2::Instance",
		BlockStorageVolume:  "AWS::EC2::Volume",
		ObjectStorageBucket: "AWS::S3::Bucket",
		ManagedDatabase:     "AWS::RDS::DBInstance",
		ServerlessFunction:  "AWS::Lambda::Function",
		LoadBalancer:        "AWS::ElasticLoadBalancingV2::LoadBalancer",
		NetworkGateway:      "AWS::EC2::NatGateway",
		NetworkAddress:      "AWS::EC2::EIP",
		ContainerCluster:    "AWS::ECS::Cluster",
		ContainerService:    "AWS::ECS::Service",
		Image:               "AWS::EC2::AMI",
		Snapshot:            "AWS::EC2::Snapshot",
		IdentityRole:        "AWS::IAM::Role",
		IdentityUser:        "AWS::IAM::User",
		NoSQLTable:          "AWS::DynamoDB::Table",
		Repository:          "AWS::ECR::Repository",
		LogGroup:            "AWS::Logs::LogGroup",
		VirtualNetwork:      "AWS::EC2::VPC",
		SecurityGroup:       "AWS::EC2::SecurityGroup",
		Subnet:              "AWS::EC2::Subnet",
		RouteTable:          "AWS::EC2::RouteTable",
		InternetGateway:     "AWS::EC2::InternetGateway",
	},
}

// canonicalByProvider is the inverse of ProviderTypes, built at init so the
// remediation generator can switch on canonical IDs instead of raw CFN
// strings.
var canonicalByProvider = map[string]map[string]string{}

func init() {
	for provider, types := range ProviderTypes {
		if canonicalByProvider[provider] == nil {
			canonicalByProvider[provider] = make(map[string]string, len(types))
		}
		for canonical, rendered := range types {
			canonicalByProvider[provider][rendered] = canonical
		}
	}
	// Also map canonical CRN service/type pairs emitted by the AWS plugin so
	// core reachability proofs, heuristics, and remediation recognize live
	// CRN resource types directly.
	awsCRNAliases := map[string]string{
		"ec2/instance":         ComputeInstance,
		"ec2/volume":           BlockStorageVolume,
		"ec2/snapshot":         Snapshot,
		"ec2/ami":              Image,
		"ec2/vpc":              VirtualNetwork,
		"ec2/subnet":           Subnet,
		"ec2/security-group":   SecurityGroup,
		"ec2/route-table":      RouteTable,
		"ec2/internet-gateway": InternetGateway,
		"ec2/nat-gateway":      NetworkGateway,
		"ec2/eip":              NetworkAddress,
		"elbv2/loadbalancer":   LoadBalancer,
		"s3/bucket":            ObjectStorageBucket,
		"rds/db-instance":      ManagedDatabase,
		"rds/instance":         ManagedDatabase,
		"rds/cluster":          ManagedDatabase,
		"rds/snapshot":         Snapshot,
		"dynamodb/table":       NoSQLTable,
		"lambda/function":      ServerlessFunction,
		"eks/cluster":          ContainerCluster,
		"ecs/cluster":          ContainerCluster,
		"ecs/service":          ContainerService,
		"ecr/repository":       Repository,
		"iam/role":             IdentityRole,
		"iam/user":             IdentityUser,
		"logs/log-group":       LogGroup,
	}
	if canonicalByProvider["aws"] == nil {
		canonicalByProvider["aws"] = make(map[string]string, len(awsCRNAliases))
	}
	for alias, canonical := range awsCRNAliases {
		canonicalByProvider["aws"][alias] = canonical
	}
}

// CanonicalType returns the provider-neutral canonical identifier for a
// provider-specific type string. If the provider is unknown or the type is
// not registered, it returns ("", false).
func CanonicalType(provider, typ string) (string, bool) {
	m, ok := canonicalByProvider[provider]
	if !ok {
		return "", false
	}
	c, ok := m[typ]
	return c, ok
}

// Render returns the provider-specific rendering of a canonical type. If the
// provider or canonical type is unknown, it returns the canonical type itself
// so callers always have a non-empty value to display or log.
func Render(provider, canonical string) string {
	if rendered, ok := ProviderTypes[provider][canonical]; ok {
		return rendered
	}
	return canonical
}

// MustRender is like Render but panics if the canonical type is unknown for
// the provider. It is intended for tests and build-time constants.
func MustRender(provider, canonical string) string {
	if rendered, ok := ProviderTypes[provider][canonical]; ok {
		return rendered
	}
	panic("resources: no rendering for provider " + provider + " canonical " + canonical)
}
