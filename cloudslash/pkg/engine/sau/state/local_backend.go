// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package state

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/DrSkyle/cloudslash/v2/pkg/engine/sau/crdt"
	"github.com/dgraph-io/badger/v4"
)

// LocalBackend implements StateBackend using an embedded BadgerDB.
// This provides zero-dependency crash durability for local CLI executions.
type LocalBackend struct {
	db *badger.DB
}

// NewLocalBackend initializes a BadgerDB instance.
func NewLocalBackend(path string) (*LocalBackend, error) {
	opts := badger.DefaultOptions(path).WithSyncWrites(true)
	opts.Logger = nil // Suppress verbose badger logging
	db, err := badger.Open(opts)
	if err != nil {
		return nil, err
	}
	return &LocalBackend{db: db}, nil
}

// SaveIntent persists the DeltaState to BadgerDB with SyncWrites guaranteed.
func (b *LocalBackend) SaveIntent(ctx context.Context, intentType IntentType, id string, state *crdt.DeltaState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := localIntentKey(intentType, id)
	if err != nil {
		return err
	}
	if state == nil {
		return errors.New("intent state is required")
	}
	val, err := json.Marshal(state)
	if err != nil {
		return err
	}

	return b.db.Update(func(txn *badger.Txn) error {
		// SyncWrites is enabled when opening the database.
		return txn.Set(key, val)
	})
}

// LoadIntent retrieves a stored DeltaState for recovery.
func (b *LocalBackend) LoadIntent(ctx context.Context, intentType IntentType, id string) (*crdt.DeltaState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key, err := localIntentKey(intentType, id)
	if err != nil {
		return nil, err
	}
	var state crdt.DeltaState

	err = b.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get(key)
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			return json.Unmarshal(val, &state)
		})
	})

	if err != nil {
		if err == badger.ErrKeyNotFound {
			return nil, fmt.Errorf("saga intent %s not found", id)
		}
		return nil, err
	}
	return &state, nil
}

// ListPendingIntents retrieves all saga states that are in flight and require recovery.
func (b *LocalBackend) ListPendingIntents(ctx context.Context, intentType IntentType) (map[string]*crdt.DeltaState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prefix, err := localIntentPrefix(intentType)
	if err != nil {
		return nil, err
	}
	pending := make(map[string]*crdt.DeltaState)

	err = b.db.View(func(txn *badger.Txn) error {
		it := txn.NewIterator(badger.DefaultIteratorOptions)
		defer it.Close()

		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			item := it.Item()
			err := item.Value(func(val []byte) error {
				var state crdt.DeltaState
				if err := json.Unmarshal(val, &state); err != nil {
					return err
				}

				status, _ := state.Get("status").(string)
				if status != "completed" && status != "rolled_back" && status != "cancelled" && status != "success" {
					sagaID := string(item.Key()[len(prefix):])
					pending[sagaID] = &state
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	})

	return pending, err
}

// DeleteIntent removes a completed intent from storage
func (b *LocalBackend) DeleteIntent(ctx context.Context, intentType IntentType, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := localIntentKey(intentType, id)
	if err != nil {
		return err
	}

	return b.db.Update(func(txn *badger.Txn) error {
		return txn.Delete(key)
	})
}

// Lock is an exclusive durable claim within this local database. Badger itself
// excludes a second process opening the same directory. A crash retains claims;
// recovery must reconcile the recorded intent before releasing its token.
func (b *LocalBackend) Lock(ctx context.Context, resourceID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if resourceID == "" {
		return "", errors.New("resource identity is required")
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(entropy[:])
	key := []byte("lock:" + resourceID)
	err := b.db.Update(func(txn *badger.Txn) error {
		if _, err := txn.Get(key); err == nil {
			return errors.New("resource already locked; reconcile its pending intent before retrying")
		} else if !errors.Is(err, badger.ErrKeyNotFound) {
			return err
		}
		return txn.Set(key, []byte(token))
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (b *LocalBackend) Unlock(ctx context.Context, resourceID, lockID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if resourceID == "" || lockID == "" {
		return errors.New("resource and lock token are required")
	}
	return b.db.Update(func(txn *badger.Txn) error {
		key := []byte("lock:" + resourceID)
		item, err := txn.Get(key)
		if err != nil {
			return err
		}
		if err := item.Value(func(value []byte) error {
			if string(value) != lockID {
				return errors.New("lock ownership mismatch")
			}
			return nil
		}); err != nil {
			return err
		}
		return txn.Delete(key)
	})
}

func localIntentPrefix(kind IntentType) ([]byte, error) {
	switch kind {
	case IntentTypeSaga:
		return []byte("saga:"), nil
	case IntentTypeAction:
		return []byte("action:"), nil
	default:
		return nil, errors.New("unknown intent type")
	}
}
func localIntentKey(kind IntentType, id string) ([]byte, error) {
	if id == "" {
		return nil, errors.New("intent identity is required")
	}
	prefix, err := localIntentPrefix(kind)
	if err != nil {
		return nil, err
	}
	return append(prefix, id...), nil
}

// Close gracefully flushes data and closes the DB.
func (b *LocalBackend) Close() error {
	return b.db.Close()
}
