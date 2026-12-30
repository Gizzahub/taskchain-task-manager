package taskruntime

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// A mutating command waits this long for another holder before it refuses.
// Worktree creation and finish checks hold the lock for seconds, so the bound
// covers those but not a stuck owner.
const (
	defaultContentionWait = 30 * time.Second
	contentionPoll        = 50 * time.Millisecond
)

func (s *Service) lockContentionWait() time.Duration {
	if s.contentionWait > 0 {
		return s.contentionWait
	}
	return defaultContentionWait
}

// lockRefusal answers a command that failed to take its first mutation lock.
// The command has recorded nothing at that point, so after contention or a
// canceled wait the same command is safe to run again. Any other failure is a
// storage or reclaim error and keeps the caller's own next action.
func (s *Service) lockRefusal(ctx context.Context, store stateStore, task string, err error, next string) Response {
	const unchanged = "this command changed nothing"
	switch {
	case ctx.Err() != nil && errors.Is(err, ctx.Err()) && errors.Is(err, errMutationLockExists):
		res := response(StatusBlocked, task, "waiting for the task runtime mutation lock was canceled: "+ctx.Err().Error(), unchanged+"; run the same command again")
		res.Lock = store.heldLock(s.now())
		return res
	case errors.Is(err, context.DeadlineExceeded) && errors.Is(err, errMutationLockExists):
		lock := store.heldLock(s.now())
		res := response(StatusBlocked, task,
			fmt.Sprintf("%s: %s; waited %s for %s", errMutationLockExists, store.lockPath(), s.lockContentionWait(), describeHolder(lock)),
			unchanged+"; run the same command again after the holder finishes; if it does not finish, inspect the mutation lock with run-doctor")
		res.Lock = lock
		return res
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return response(StatusBlocked, task, "mutation lock acquisition stopped: "+err.Error(), unchanged+"; run the same command again")
	default:
		return response(StatusBlocked, task, err.Error(), next)
	}
}

// heldLock reads the current holder. It is nil when the lock is gone or
// unreadable, because a response must not name a holder it did not see.
func (s stateStore) heldLock(now time.Time) *LockInfo {
	lock, err := s.lockInfo(now)
	if err != nil {
		return nil
	}
	return &lock
}

func describeHolder(lock *LockInfo) string {
	switch {
	case lock == nil:
		return "a holder that has since released it"
	case lock.PID <= 0:
		return "a holder that recorded no pid"
	case lock.Host == "":
		return fmt.Sprintf("pid %d on an unrecorded host", lock.PID)
	default:
		return fmt.Sprintf("pid %d on %s", lock.PID, lock.Host)
	}
}
