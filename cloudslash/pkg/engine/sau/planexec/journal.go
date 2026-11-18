// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package planexec

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

var ErrAlreadyStarted = errors.New("plan execution: a local session already exists; inspect it before retrying")

// Event is a hash-chained, fsynced local action record. External evidence
// transport can consume it later without changing the execution boundary.
type Event struct {
	Type            string `json:"type"`
	ActionIndex     int    `json:"action_index,omitempty"`
	FindingID       string `json:"finding_id,omitempty"`
	BaselineDigest  string `json:"baseline_digest,omitempty"`
	CompensationRef string `json:"compensation_ref,omitempty"`
	ProofDigest     string `json:"proof_digest,omitempty"`
	PlanDigest      string `json:"plan_digest,omitempty"`
	PreviousHash    string `json:"previous_hash,omitempty"`
	Hash            string `json:"hash"`
}

type FileStore struct{ Dir string }

// Begin creates one session per plan digest, exclusively across processes.
// An existing session is never resumed automatically because a crash can
// happen between an external mutation and the next durable event.
func (s *FileStore) Begin(planDigest string) (*Journal, error) {
	if s == nil || s.Dir == "" || !validDigest(planDigest) {
		return nil, errors.New("plan execution: invalid journal location or digest")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(s.Dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("plan execution: journal directory must be private and not a symlink")
	}
	path := filepath.Join(s.Dir, strings.TrimPrefix(planDigest, "sha256:")+".jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil, ErrAlreadyStarted
	}
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrTargetBusy
	}
	dir, err := os.Open(s.Dir)
	if err != nil {
		f.Close()
		return nil, err
	}
	err = dir.Sync()
	dir.Close()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("sync journal directory: %w", err)
	}
	j := &Journal{file: f}
	if err := j.Append(Event{Type: "plan_started", PlanDigest: planDigest}); err != nil {
		f.Close()
		return nil, err
	}
	return j, nil
}

type Journal struct {
	mu   sync.Mutex
	file *os.File
	last string
}

func (j *Journal) Append(event Event) error {
	if j == nil || event.Type == "" {
		return errors.New("plan execution: invalid journal event")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file == nil {
		return errors.New("plan execution: journal closed")
	}
	event.PreviousHash = j.last
	event.Hash = ""
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	event.Hash = "sha256:" + hex.EncodeToString(sum[:])
	raw, err = json.Marshal(event)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	n, err := j.file.Write(raw)
	if err != nil || n != len(raw) {
		return errors.Join(err, io.ErrShortWrite)
	}
	if err := j.file.Sync(); err != nil {
		return err
	}
	j.last = event.Hash
	return nil
}

func (j *Journal) Close() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file == nil {
		return nil
	}
	err := j.file.Close()
	j.file = nil
	return err
}

func validDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil && value[7:] == strings.ToLower(value[7:])
}

// Read validates the local chain for inspection and evidence upload. It does
// not authorize automatic replay of an interrupted external operation.
func (s *FileStore) Read(planDigest string) ([]Event, error) {
	if s == nil || s.Dir == "" || !validDigest(planDigest) {
		return nil, errors.New("plan execution: invalid journal location or digest")
	}
	path := filepath.Join(s.Dir, strings.TrimPrefix(planDigest, "sha256:")+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readEvents(f, planDigest)
}

// resume locks an existing session for compensation only. It cannot create a
// new execution and never discards a truncated or invalid journal.
func (s *FileStore) resume(planDigest string) (*Journal, []Event, error) {
	if s == nil || s.Dir == "" || !validDigest(planDigest) {
		return nil, nil, ErrUnavailable
	}
	path := filepath.Join(s.Dir, strings.TrimPrefix(planDigest, "sha256:")+".jsonl")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*Journal, []Event, error) { f.Close(); return nil, nil, err }
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return fail(errors.New("invalid recovery journal file"))
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(ErrTargetBusy)
	}
	events, err := readEvents(f, planDigest)
	if err != nil {
		return fail(err)
	}
	return &Journal{file: f, last: events[len(events)-1].Hash}, events, nil
}

func readEvents(reader io.Reader, planDigest string) ([]Event, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	// Append writes newline-delimited records. A final JSON object without
	// its delimiter may be a torn write; accepting it would also concatenate
	// the next recovery record onto that object and corrupt the journal.
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if atEOF && len(data) > 0 && !strings.ContainsRune(string(data), '\n') {
			return 0, nil, errors.New("plan execution: unterminated journal record")
		}
		return bufio.ScanLines(data, atEOF)
	})
	events := make([]Event, 0)
	previous := ""
	for scanner.Scan() {
		if len(events) >= 1000 {
			return nil, errors.New("plan execution: journal exceeds event limit")
		}
		var event Event
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil || event.Type == "" || event.PreviousHash != previous || !validDigest(event.Hash) {
			return nil, errors.New("plan execution: invalid journal chain")
		}
		observed := event.Hash
		event.Hash = ""
		raw, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		if observed != "sha256:"+hex.EncodeToString(sum[:]) {
			return nil, errors.New("plan execution: journal hash mismatch")
		}
		event.Hash = observed
		if len(events) == 0 && (event.Type != "plan_started" || event.PlanDigest != planDigest) {
			return nil, errors.New("plan execution: journal plan binding mismatch")
		}
		events = append(events, event)
		previous = observed
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, errors.New("plan execution: empty journal")
	}
	return events, nil
}
