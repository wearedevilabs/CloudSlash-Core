// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

//go:build unix

// Package fslock holds the few filesystem primitives that differ between
// Unix and Windows: advisory file locks, no-follow opens and private-mode checks.
package fslock

import (
	"io/fs"
	"os"
	"syscall"
)

// NoFollow makes os.OpenFile refuse to follow a final symlink.
const NoFollow = syscall.O_NOFOLLOW

// TryLock takes an exclusive, non-blocking lock on f. It fails if another
// holder has the lock. The lock is released when f is closed.
func TryLock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

// IsPrivate reports whether the mode grants no access to group or others.
func IsPrivate(info fs.FileInfo) bool {
	return info.Mode().Perm()&0o077 == 0
}

// SyncDir flushes a directory's entries to disk so a created, renamed or
// removed file survives a crash.
func SyncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	err = d.Sync()
	d.Close()
	return err
}

// SyncOpenDir flushes an already open directory.
func SyncOpenDir(d *os.File) error { return d.Sync() }
