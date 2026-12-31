//go:build linux || (darwin && cgo)

package taskruntime

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
)

// Claim the entry before checking the acquired inode. Preserve a replacement
// even when the original path is occupied during restoration.
func retireOwnedMutationLock(path string, owned os.FileInfo, expected []byte, remove func(string) error, syncDir func() error, hook canonicalReadHook) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("release staging identity: %w", err)
	}
	staging := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.release-%x", filepath.Base(path), nonce))
	if err := renameLockExclusive(path, staging); err != nil {
		return fmt.Errorf("claim lock for release (original retained): %w", err)
	}
	restore := func(cause error) error {
		if err := renameLockExclusive(staging, path); err != nil {
			return errors.Join(cause, fmt.Errorf("lock release residual retained at %s: %w", staging, err), syncDir())
		}
		return errors.Join(cause, syncDir())
	}
	if err := canonicalReadPoint(hook, "lock-retired"); err != nil {
		return restore(err)
	}
	st, err := os.Lstat(staging)
	if err != nil || !st.Mode().IsRegular() || owned == nil || !os.SameFile(owned, st) {
		return restore(fmt.Errorf("refusing to remove replaced mutation lock: %v", err))
	}
	fd, err := unix.Open(staging, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return restore(fmt.Errorf("open release staging: %w", err))
	}
	file := os.NewFile(uintptr(fd), staging)
	opened, statErr := file.Stat()
	if statErr != nil || !os.SameFile(owned, opened) {
		return restore(errors.Join(fmt.Errorf("release staging identity changed: %v", statErr), file.Close()))
	}
	var readErr error
	if expected != nil {
		var data []byte
		data, readErr = io.ReadAll(io.LimitReader(file, int64(len(expected))+1))
		if !bytes.Equal(data, expected) {
			readErr = errors.Join(readErr, errors.New("release staging bytes changed"))
		}
	}
	if err := errors.Join(readErr, file.Close()); err != nil {
		return restore(err)
	}
	last, err := os.Lstat(staging)
	if err != nil || !last.Mode().IsRegular() || !os.SameFile(owned, last) {
		return restore(fmt.Errorf("release staging replaced: %v", err))
	}
	if err := remove(staging); err != nil {
		return restore(fmt.Errorf("remove owned release staging: %w", err))
	}
	return nil
}
