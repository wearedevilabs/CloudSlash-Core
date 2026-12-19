// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

//go:build windows

// Package fslock holds the few filesystem primitives that differ between
// Unix and Windows: advisory file locks, no-follow opens and private-mode checks.
package fslock

import (
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// NoFollow has no Windows equivalent as an open flag; callers still check that
// the opened file is a regular file.
const NoFollow = 0

// TryLock takes an exclusive, non-blocking lock on f. It fails if another
// holder has the lock. The lock is released when f is closed.
func TryLock(f *os.File) error {
	var overlapped windows.Overlapped
	return windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlapped)
}

// IsPrivate always reports true: Windows does not expose Unix permission bits,
// and access is controlled by the ACL of the user's profile directory.
func IsPrivate(fs.FileInfo) bool { return true }

// SyncDir checks that the directory can be opened. Windows cannot fsync a
// directory handle (the call fails with "Access is denied"); NTFS journals
// directory metadata itself and file contents are still synced by their owners.
func SyncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	return d.Close()
}

// SyncOpenDir is a no-op on Windows for the reason given on SyncDir.
func SyncOpenDir(*os.File) error { return nil }
