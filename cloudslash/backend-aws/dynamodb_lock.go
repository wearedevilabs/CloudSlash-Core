// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/google/uuid"
)

// DynamoDBLockProvider implements storage.LockProvider using AWS DynamoDB,
// reusing HashiCorp's exact Terraform state lock schema.
type DynamoDBLockProvider struct {
	client    *dynamodb.Client
	tableName string
}

// NewDynamoDBLockProvider creates a DynamoDB-backed lock provider.
func NewDynamoDBLockProvider(client *dynamodb.Client, tableName string) storage.LockProvider {
	return &DynamoDBLockProvider{client: client, tableName: tableName}
}

// AcquireLock acquires an exclusive lock for resourceID and returns a lock token.
func (p *DynamoDBLockProvider) AcquireLock(ctx context.Context, resourceID string) (string, error) {
	lockID := "sau-lock-" + uuid.NewString()

	// Create JSON payload exactly how Terraform CLI does it.
	info := fmt.Sprintf(`{"ID":"%s","Operation":"sau_state_reconciliation","Info":"sau state surgeon","Who":"sau-cli","Version":"1.0.0","Created":"%s","Path":"%s"}`,
		lockID, time.Now().UTC().Format(time.RFC3339), resourceID)

	_, err := p.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(p.tableName),
		Item: map[string]types.AttributeValue{
			"LockID": &types.AttributeValueMemberS{Value: resourceID},
			"Info":   &types.AttributeValueMemberS{Value: info},
			"ttl":    &types.AttributeValueMemberN{Value: strconv.FormatInt(time.Now().Add(15*time.Minute).Unix(), 10)},
		},
		ConditionExpression: aws.String("attribute_not_exists(LockID)"), // Fails if already locked!
	})

	if err != nil {
		// If ConditionalCheckFailed, someone else has the lock.
		// Passing it up allows the caller to retry or fail.
		return "", err
	}

	return lockID, nil
}

// ReleaseLock releases the lock previously acquired for resourceID.
func (p *DynamoDBLockProvider) ReleaseLock(ctx context.Context, resourceID string, lockID string) error {
	// Conditional delete: the lock UUID must match to prevent unauthenticated lock stealing.
	_, err := p.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(p.tableName),
		Key: map[string]types.AttributeValue{
			"LockID": &types.AttributeValueMemberS{Value: resourceID},
		},
		ConditionExpression: aws.String("contains(Info, :lockID)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":lockID": &types.AttributeValueMemberS{Value: lockID},
		},
	})
	return err
}
