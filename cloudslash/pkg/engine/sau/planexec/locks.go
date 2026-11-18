package planexec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/DrSkyle/cloudslash/v2/pkg/core"
)

var ErrTargetBusy = errors.New("plan execution: target is owned by another local execution or unresolved recovery")

// Kernel locks serialize live processes. Durable ownership survives a crash and
// permits only explicit recovery of the same plan until reconciliation finishes.
// This protects one local store, not independent executors on other machines.
func (s *FileStore) lockTargets(plan core.Plan, recovery ...bool) (func(bool), error) {
	if s == nil || s.Dir == "" || !validDigest(plan.Digest) {
		return nil, ErrUnavailable
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(s.Dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("plan execution: store directory must be private")
	}
	dir := filepath.Join(s.Dir, "targets")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err = os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("plan execution: target directory must be private")
	}
	// Persist the target directory itself before any ownership can authorize work.
	parent, err := os.Open(s.Dir)
	if err != nil {
		return nil, err
	}
	err = parent.Sync()
	parent.Close()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(plan.Actions))
	seen := map[string]bool{}
	for _, action := range plan.Actions {
		sum := sha256.Sum256([]byte(action.CRN))
		name := hex.EncodeToString(sum[:])
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	sort.Strings(names)
	var files []*os.File
	var retained []bool
	closeFiles := func() {
		for _, f := range files {
			f.Close()
		}
	}
	for _, name := range names {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
		if err != nil {
			closeFiles()
			return nil, err
		}
		files = append(files, f)
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			closeFiles()
			return nil, errors.New("invalid target ownership file")
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			closeFiles()
			return nil, ErrTargetBusy
		}
		raw, err := io.ReadAll(io.LimitReader(f, 128))
		if err != nil {
			closeFiles()
			return nil, err
		}
		owner := strings.TrimSpace(string(raw))
		if len(raw) > 0 && owner == "" {
			closeFiles()
			return nil, ErrTargetBusy
		}
		retained = append(retained, owner != "")
		if owner != "" && (owner != plan.Digest || len(recovery) != 1 || !recovery[0]) {
			closeFiles()
			return nil, ErrTargetBusy
		}
	}
	// Claim all targets durably before returning. A failed write conservatively
	// leaves ownership in place; no mutation may start after this error.
	for i, f := range files {
		if retained[i] {
			continue
		}
		if _, err := f.WriteAt([]byte(plan.Digest+"\n"), 0); err != nil {
			closeFiles()
			return nil, err
		}
		if err := f.Sync(); err != nil {
			closeFiles()
			return nil, err
		}
	}
	directory, err := os.Open(dir)
	if err != nil {
		closeFiles()
		return nil, err
	}
	err = directory.Sync()
	directory.Close()
	if err != nil {
		closeFiles()
		return nil, err
	}
	released := false
	return func(reconciled bool) {
		if released {
			return
		}
		released = true
		for _, f := range files {
			// Never unlink an inode while it is locked: another process could acquire
			// a different inode under the same name and escape serialization.
			if reconciled {
				if err := f.Truncate(0); err == nil {
					_ = f.Sync()
				}
			}
			f.Close()
		}
	}, nil
}
