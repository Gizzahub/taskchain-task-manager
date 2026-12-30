package taskruntime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A live lock is never removed. Reclaim runs only from a mutating command,
// and only after the bytes still name a dead pid on this host.
const (
	reclaimGuardPoll = 10 * time.Millisecond
	reclaimGuardWait = 500 * time.Millisecond
)

var errMutationLockExists = errors.New("task runtime mutation lock exists")
var errMutationLockRelease = errors.New("mutation lock release failed")
var errMutationLockAcquisition = errors.New("mutation lock acquisition failed")

var (
	errAuthorityLeaseExpired = errors.New("authority lease is no longer valid")
	errAuthorityWriter       = errors.New("canonical authority writer is not eligible")
	errAuthorityLegacy       = errors.New("legacy runtime configuration has no authority lease")
)

type ownedMutationLock struct {
	store    stateStore
	path     string
	data     []byte
	info     os.FileInfo
	released bool
	hook     canonicalReadHook
}

func (l *ownedMutationLock) release() error {
	if l == nil || l.released {
		return nil
	}
	current, err := l.store.fsReadFile(l.path)
	if l.hook != nil {
		err = errors.Join(err, l.hook("release-read"))
	}
	if err != nil {
		return fmt.Errorf("read owned mutation lock for release: %w", err)
	}
	st, err := os.Lstat(l.path)
	if l.hook != nil {
		err = errors.Join(err, l.hook("release-stat"))
	}
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return fmt.Errorf("stat owned mutation lock for release: %w", err)
	}
	if !os.SameFile(l.info, st) || !bytes.Equal(current, l.data) {
		return fmt.Errorf("refusing to remove replaced mutation lock")
	}
	if err := retireOwnedMutationLock(l.path, l.info, l.data, l.store.fsRemove, l.store.fsSyncDir, l.hook); err != nil {
		return fmt.Errorf("retire owned mutation lock: %w", err)
	}
	// Removal has happened even when durability or an injected operation result
	// is unknown. Do not permit this handle to be reused as a held lock.
	l.released = true
	removeErr := canonicalReadPoint(l.hook, "release-remove")
	syncErr := errors.Join(l.store.fsSyncDir(), canonicalReadPoint(l.hook, "release-dir-sync"))
	if err := errors.Join(removeErr, syncErr); err != nil {
		return fmt.Errorf("release mutation lock durability: %w", err)
	}
	return nil
}

func (s stateStore) lockOwned() (*ownedMutationLock, error) {
	return s.lockOwnedHook(nil)
}

func (s stateStore) lockOwnedHook(hook canonicalReadHook) (*ownedMutationLock, error) {
	path := s.lockPath()
	if err := s.init(); err != nil {
		return nil, err
	}
	f, err := s.fsOpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil && os.IsExist(err) {
		if reclaimErr := s.reclaimDeadLock(); reclaimErr != nil {
			return nil, reclaimErr
		}
		f, err = s.fsOpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	}
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("%w: %s", errMutationLockExists, path)
		}
		return nil, err
	}
	createdInfo, statErr := f.Stat()
	if statErr != nil {
		// Without a descriptor identity, the pathname cannot safely be removed.
		return nil, errors.Join(fmt.Errorf("stat owned mutation lock (lock retained): %w", statErr), f.Close())
	}
	removeOwn := func() error {
		if err := retireOwnedMutationLock(path, createdInfo, nil, s.fsRemove, s.fsSyncDir, hook); err != nil {
			return err
		}
		return s.fsSyncDir()
	}
	cleanup := func(cause error) (*ownedMutationLock, error) {
		return nil, errors.Join(cause, f.Close(), removeOwn())
	}
	data := []byte(fmt.Sprintf("pid=%d host=%s created=%s\n", os.Getpid(), lockHost(), time.Now().UTC().Format(time.RFC3339)))
	if _, err := f.Write(data); err != nil {
		return cleanup(fmt.Errorf("write mutation lock metadata: %w", err))
	}
	if err := canonicalReadPoint(hook, "lock-write"); err != nil {
		return cleanup(err)
	}
	if err := errors.Join(f.Sync(), canonicalReadPoint(hook, "lock-sync")); err != nil {
		return cleanup(fmt.Errorf("sync mutation lock: %w", err))
	}
	if err := errors.Join(f.Close(), canonicalReadPoint(hook, "lock-close")); err != nil {
		return nil, errors.Join(fmt.Errorf("close mutation lock: %w", err), removeOwn())
	}
	if err := errors.Join(s.fsSyncDir(), canonicalReadPoint(hook, "lock-dir-sync")); err != nil {
		return nil, errors.Join(fmt.Errorf("sync mutation lock directory: %w", err), removeOwn())
	}
	return &ownedMutationLock{store: s, path: path, data: data, info: createdInfo, hook: hook}, nil
}

func (s stateStore) lockPath() string { return filepath.Join(s.dir, "mutation.lock") }

func (s stateStore) guardPath() string { return s.lockPath() + ".reclaim" }

// lock creates mutation.lock. An existing lock is reclaimed only when its
// owner is a dead process on this host. Two reclaimers serialize on a
// short-lived guard and re-read the bytes before deleting, so the slower
// one cannot remove the lock the faster one just took.
func (s stateStore) lock() (func() error, error) {
	return s.acquireMutationLock(true)
}

func (s stateStore) acquireMutationLock(reclaim bool) (func() error, error) {
	if err := s.init(); err != nil {
		return nil, err
	}
	path := s.lockPath()
	f, err := s.fsOpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if reclaim && os.IsExist(err) {
		if reclaimErr := s.reclaimDeadLock(); reclaimErr != nil {
			return nil, reclaimErr
		}
		f, err = s.fsOpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	}
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("%w: %s", errMutationLockExists, path)
		}
		return nil, err
	}
	info, statErr := f.Stat()
	if statErr != nil {
		// Without a descriptor identity, the pathname cannot safely be removed.
		return nil, errors.Join(fmt.Errorf("stat mutation lock (lock retained): %w", statErr), f.Close())
	}
	release := func() error {
		if err := s.releaseAcquiredLock(path, info); err != nil {
			return fmt.Errorf("%w: %w", errMutationLockRelease, err)
		}
		return nil
	}
	failed := func(writeErr error) (func() error, error) {
		return nil, errors.Join(writeErr, f.Close(), release())
	}
	if _, err := fmt.Fprintf(f, "pid=%d host=%s created=%s\n", os.Getpid(), lockHost(), time.Now().UTC().Format(time.RFC3339)); err != nil {
		return failed(fmt.Errorf("write mutation lock metadata: %w", err))
	}
	if err := f.Sync(); err != nil {
		return failed(fmt.Errorf("sync mutation lock: %w", err))
	}
	if err := f.Close(); err != nil {
		return nil, errors.Join(fmt.Errorf("close mutation lock: %w", err), release())
	}
	if err := s.fsSyncDir(); err != nil {
		return nil, errors.Join(fmt.Errorf("sync mutation lock directory: %w", err), release())
	}
	return release, nil
}

// releaseAcquiredLock unlinks path only when it is still the regular file
// acquired in lock. A replacement inode or a symlink stays in place.
// A real store on Darwin claims that directory entry before comparing
// identity. Fixture stores and other platforms compare device and inode
// through the store filesystem, then remove only on a match.
func (s stateStore) releaseAcquiredLock(path string, owned os.FileInfo) error {
	if owned == nil {
		return errors.New("mutation lock has no acquired identity")
	}
	if s.fixtureRoot == nil {
		if err := retireOwnedMutationLock(path, owned, nil, s.fsRemove, s.fsSyncDir, nil); !errors.Is(err, errCanonicalUnavailable) {
			if err != nil {
				return err
			}
			return s.fsSyncDir()
		}
	}
	st, err := s.fsLstat(path)
	if err != nil {
		return fmt.Errorf("stat mutation lock for release: %w", err)
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() || !os.SameFile(owned, st) {
		return errors.New("refusing to remove replaced mutation lock")
	}
	if err := s.fsRemove(path); err != nil {
		return fmt.Errorf("remove mutation lock: %w", err)
	}
	return s.fsSyncDir()
}

func (s stateStore) reclaimDeadLock() (resultErr error) {
	path := s.lockPath()
	seen, err := s.fsReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read mutation lock: %w", err)
	}
	info := s.parseLockInfo(seen, time.Now())
	if !info.Reclaimable {
		return fmt.Errorf("%w: %s", errMutationLockExists, path)
	}
	guardPath := s.guardPath()
	guard, err := s.fsOpenFile(guardPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	for wait := time.Duration(0); err != nil && os.IsExist(err) && wait < reclaimGuardWait; wait += reclaimGuardPoll {
		time.Sleep(reclaimGuardPoll)
		if _, statErr := s.fsStat(path); statErr != nil {
			if os.IsNotExist(statErr) {
				return nil
			}
			return fmt.Errorf("stat mutation lock during reclaim: %w", statErr)
		}
		guard, err = s.fsOpenFile(guardPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	}
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("task runtime mutation lock reclaim is in progress or was interrupted; inspect and remove %s", guardPath)
		}
		return fmt.Errorf("create mutation lock reclaim guard: %w", err)
	}
	defer func() {
		if err := s.fsRemove(guardPath); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("%w: remove reclaim guard: %w", errMutationLockRelease, err))
		}
	}()
	if err := guard.Close(); err != nil {
		return fmt.Errorf("close mutation lock reclaim guard: %w", err)
	}
	current, err := s.fsReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reread mutation lock: %w", err)
	}
	if !bytes.Equal(current, seen) {
		return fmt.Errorf("%w: %s", errMutationLockExists, path)
	}
	if err := s.fsRemove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove dead-owner mutation lock: %w", err)
	}
	if err := s.fsSyncDir(); err != nil {
		return fmt.Errorf("sync reclaimed mutation lock directory: %w", err)
	}
	return nil
}

// lockBlocks reports whether a reader should treat the ledger as mid-mutation.
// A dead-owner lock does not block, because the next mutation reclaims it.
// A lock that exists but cannot be read does block.
func (s stateStore) lockBlocks(now time.Time) bool {
	lock, err := s.lockInfo(now)
	if err != nil {
		return !os.IsNotExist(err)
	}
	return !lock.Reclaimable
}

func (s stateStore) lockInfo(now time.Time) (LockInfo, error) {
	b, err := s.fsReadFile(s.lockPath())
	if err != nil {
		return LockInfo{}, err
	}
	return s.parseLockInfo(b, now), nil
}

func (s stateStore) parseLockInfo(b []byte, now time.Time) LockInfo {
	info := LockInfo{Path: s.lockPath()}
	for _, field := range strings.Fields(string(b)) {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch key {
		case "pid":
			info.PID, _ = strconv.Atoi(value)
		case "host":
			info.Host = value
		case "created":
			info.CreatedAt, _ = time.Parse(time.RFC3339, value)
		}
	}
	if !info.CreatedAt.IsZero() {
		age := now.UTC().Sub(info.CreatedAt)
		if age > 0 {
			info.AgeSeconds = int64(age.Seconds())
		}
	}
	if info.PID > 0 {
		running := pidRunning(info.PID)
		info.PIDRunning = &running
		info.Reclaimable = !running && info.Host != "" && info.Host == lockHost()
	}
	return info
}

// pidRunning is replaceable in tests so a recorded pid can be dead or alive
// without depending on which pids the machine has free.
var pidRunning = func(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	signalErr := process.Signal(syscall.Signal(0))
	return signalErr == nil || errors.Is(signalErr, syscall.EPERM)
}

// lockHost is the OS hostname with whitespace replaced, because the lock
// file is a single line of space-separated fields. An unknown hostname is
// empty and therefore never reclaimable. It is not the task owner host.
func lockHost() string {
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(host), "_")
}

// lockWait retries contention only; storage/reclaim failures remain visible.
func (s stateStore) lockWait(ctx context.Context, wait, poll time.Duration) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return waitForLock(ctx, poll, s.lock)
}

func waitForLock(ctx context.Context, poll time.Duration, acquire func() (func() error, error)) (func() error, error) {
	// A slow store call may consume the deadline without encountering a holder.
	var contention error
	for {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, contention)
		}
		unlock, err := acquire()
		if err == nil {
			if canceled := ctx.Err(); canceled != nil {
				return nil, errors.Join(canceled, contention, unlock())
			}
			return unlock, nil
		}
		if !onlyLockContention(err) {
			if canceled := ctx.Err(); canceled != nil {
				return nil, fmt.Errorf("%w: %w", errMutationLockAcquisition, errors.Join(err, canceled))
			}
			return nil, err
		}
		contention = errMutationLockExists
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, errors.Join(ctx.Err(), contention)
		case <-timer.C:
		}
	}
}

// A reclaim guard cleanup failure can accompany contention. Retrying that
// acquisition would discard the cleanup error and risk a second mutation.
func onlyLockContention(err error) bool {
	return errors.Is(err, errMutationLockExists) && !lockStorageFailed(err)
}

// A canceled wait can also have failed to release a newly acquired lock.
// The normal contention advice is safe only when cleanup succeeded.
func (s *Service) mutationLockRefusal(ctx context.Context, store stateStore, task string, err error) Response {
	const next = "inspect the mutation lock with run-doctor"
	if lockStorageFailed(err) {
		return response(StatusBlocked, task, err.Error(), next)
	}
	return s.lockRefusal(ctx, store, task, err, next)
}

func lockStorageFailed(err error) bool {
	return errors.Is(err, errMutationLockRelease) || errors.Is(err, errMutationLockAcquisition)
}

func joinLockRelease(resultErr *error, unlock func() error) {
	if err := unlock(); err != nil {
		*resultErr = errors.Join(*resultErr, err)
	}
}

// Keep the recorded result, including terminal status and provider diagnostics.
// A cleanup failure must never turn a completed operation into a retry request.
func reportLockRelease(res *Response, code *int, err error) {
	if err == nil {
		return
	}
	if res.Reason != "" {
		res.Reason += "; "
	}
	res.Reason += err.Error()
	res.Warnings = append(res.Warnings, err.Error())
	res.NextAction = "inspect the mutation lock and recorded outcome before taking further action"
	res.AllowedActions = []string{"run-status"}
	res.FinishReady = false
	if code != nil && *code == 0 {
		*code = 1
	}
}
