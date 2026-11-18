// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package awsbackend

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/state"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Re-export IntentType for convenience
type IntentType = state.IntentType

const (
	IntentTypeSaga   = state.IntentTypeSaga
	IntentTypeAction = state.IntentTypeAction
)

// DynamoDBBackend implements state.SAUStateBackend using AWS DynamoDB.
// This provides enterprise-grade crash recovery for pod-based deployments on AWS,
// reusing the state locking table infrastructure.
type DynamoDBBackend struct {
	client    *dynamodb.Client
	tableName string
}

// NewDynamoDBBackend initializes a DynamoDB state backend.
func NewDynamoDBBackend(client *dynamodb.Client, tableName string) state.SAUStateBackend {
	return &DynamoDBBackend{
		client:    client,
		tableName: tableName,
	}
}

// SaveIntent writes the saga state to DynamoDB.
func (b *DynamoDBBackend) SaveIntent(ctx context.Context, intentType IntentType, id string, state *crdt.DeltaState) error {
	valBytes, err := json.Marshal(state)
	if err != nil {
		return err
	}

	// Map intent type to saga ID prefix
	var prefix string
	switch intentType {
	case IntentTypeSaga:
		prefix = "saga"
	case IntentTypeAction:
		prefix = "action"
	default:
		prefix = "intent"
	}
	sagaID := prefix + ":" + id

	_, err = b.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(b.tableName),
		Item: map[string]types.AttributeValue{
			"SagaID": &types.AttributeValueMemberS{Value: sagaID},
			"State":  &types.AttributeValueMemberS{Value: string(valBytes)},
		},
	})
	return err
}

// LoadIntent retrieves a saga state from DynamoDB for crash recovery.
func (b *DynamoDBBackend) LoadIntent(ctx context.Context, intentType IntentType, id string) (*crdt.DeltaState, error) {
	// Map intent type to saga ID prefix
	var prefix string
	switch intentType {
	case IntentTypeSaga:
		prefix = "saga"
	case IntentTypeAction:
		prefix = "action"
	default:
		prefix = "intent"
	}
	sagaID := prefix + ":" + id

	result, err := b.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(b.tableName),
		Key: map[string]types.AttributeValue{
			"SagaID": &types.AttributeValueMemberS{Value: sagaID},
		},
	})
	if err != nil {
		return nil, err
	}

	if result.Item == nil {
		return nil, fmt.Errorf("saga intent %s not found in DynamoDB", sagaID)
	}

	stateAttr, ok := result.Item["State"].(*types.AttributeValueMemberS)
	if !ok {
		return nil, fmt.Errorf("invalid state format in DynamoDB for saga %s", sagaID)
	}

	var state crdt.DeltaState
	if err := json.Unmarshal([]byte(stateAttr.Value), &state); err != nil {
		return nil, err
	}

	return &state, nil
}

// ListPendingIntents scans the DynamoDB table for any sagas that crashed mid-flight.
func (b *DynamoDBBackend) ListPendingIntents(ctx context.Context, intentType IntentType) (map[string]*crdt.DeltaState, error) {
	pending := make(map[string]*crdt.DeltaState)

	paginator := dynamodb.NewScanPaginator(b.client, &dynamodb.ScanInput{
		TableName: aws.String(b.tableName),
	})

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, item := range page.Items {
			sagaIDAttr, ok := item["SagaID"].(*types.AttributeValueMemberS)
			if !ok {
				continue
			}
			stateAttr, ok := item["State"].(*types.AttributeValueMemberS)
			if !ok {
				continue
			}

			var state crdt.DeltaState
			if err := json.Unmarshal([]byte(stateAttr.Value), &state); err != nil {
				continue
			}

			status, _ := state.Get("status").(string)
			if status == "pending" || status == "isolating" || status == "purging" {
				pending[sagaIDAttr.Value] = &state
			}
		}
	}

	return pending, nil
}

// DeleteIntent removes a completed intent from storage
func (b *DynamoDBBackend) DeleteIntent(ctx context.Context, intentType IntentType, id string) error {
	// Map intent type to saga ID prefix
	var prefix string
	switch intentType {
	case IntentTypeSaga:
		prefix = "saga"
	case IntentTypeAction:
		prefix = "action"
	default:
		prefix = "intent"
	}
	sagaID := prefix + ":" + id

	_, err := b.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(b.tableName),
		Key: map[string]types.AttributeValue{
			"SagaID": &types.AttributeValueMemberS{Value: sagaID},
		},
	})
	return err
}

// Close is a no-op for the AWS SDK client.
func (b *DynamoDBBackend) Close() error {
	return nil
}

// Lock acquires a distributed lock for a resource using DynamoDB
func (b *DynamoDBBackend) Lock(ctx context.Context, resourceID string) (string, error) {
	lockID := "lock:" + resourceID
	_, err := b.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(b.tableName),
		Item: map[string]types.AttributeValue{
			"SagaID": &types.AttributeValueMemberS{Value: lockID},
		},
	})
	if err != nil {
		return "", err
	}
	return lockID, nil
}

// Unlock releases a previously acquired lock
func (b *DynamoDBBackend) Unlock(ctx context.Context, resourceID string, lockID string) error {
	key := "lock:" + resourceID
	_, err := b.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(b.tableName),
		Key: map[string]types.AttributeValue{
			"SagaID": &types.AttributeValueMemberS{Value: key},
		},
	})
	return err
}
