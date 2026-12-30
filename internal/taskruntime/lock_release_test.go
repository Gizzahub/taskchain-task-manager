package taskruntime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestLegacyUnlockKeepsReplacementLock(t *testing.T) {
	store := newStateStore(t.TempDir())
	unlock, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	original := store.lockPath()
	moved := original + ".own"
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("foreign-lock\n")
	if err := os.WriteFile(original, foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unlock(); !errors.Is(err, errMutationLockRelease) {
		t.Fatalf("replacement release error = %v", err)
	}
	got, err := os.ReadFile(original)
	if err != nil || !bytes.Equal(got, foreign) {
		t.Fatalf("replacement = %q err=%v", got, err)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("acquired lock missing after rename: %v", err)
	}
}

func TestLegacyUnlockReportsMissingPath(t *testing.T) {
	store := newStateStore(t.TempDir())
	unlock, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.lockPath()); err != nil {
		t.Fatal(err)
	}
	if err := unlock(); !errors.Is(err, os.ErrNotExist) || !errors.Is(err, errMutationLockRelease) {
		t.Fatalf("missing lock release error = %v", err)
	}
}

func TestLegacyLockGuardPreservesCallbackAndReleaseErrors(t *testing.T) {
	for _, cleanup := range []bool{false, true} {
		w := newEndWorld(t)
		svc := w.service()
		path := newStateStore(w.common).lockPath()
		failure := errors.New("callback failed")
		calls := 0
		apply := func() error {
			calls++
			if err := os.Rename(path, path+".own"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path+".own", path); err != nil {
				t.Fatal(err)
			}
			return failure
		}
		var err error
		if cleanup {
			err = svc.ProtectCleanup(context.Background(), []string{"unrelated"}, apply)
		} else {
			err = svc.ProtectLock(context.Background(), apply)
		}
		if calls != 1 || !errors.Is(err, failure) || !errors.Is(err, errMutationLockRelease) {
			t.Fatalf("cleanup=%v calls=%d err=%v", cleanup, calls, err)
		}
		if target, err := os.Readlink(path); err != nil || target != path+".own" {
			t.Fatalf("replacement symlink changed: %q %v", target, err)
		}
	}
}

func TestLegacyLockReleasePreservesStartResult(t *testing.T) {
	w, svc, _ := contendedWorld(t, func(call int, path string) bool {
		if call == 2 {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
		return true
	})
	runner := svc.runner
	path := newStateStore(w.common).lockPath()
	svc.runner = scriptRunner{fn: func(ctx context.Context, req CommandRequest) (CommandResult, error) {
		if req.Command == "wt" && containsArg(req.Args, "list") {
			if err := os.Rename(path, path+".own"); err != nil {
				t.Fatal(err)
			}
		}
		return runner.Run(ctx, req)
	}}
	before := w.executions()
	res := svc.Start(context.Background(), w.execution.Task, TypeFeat, true)
	if res.Status != StatusActive || res.Execution == nil || res.Execution.Branch != w.branch ||
		!strings.Contains(res.Reason, "existing execution returned") || !strings.Contains(res.Reason, "mutation lock release failed") ||
		strings.Contains(res.NextAction, "retry") || w.executions() != before {
		t.Fatalf("start result = %+v", res)
	}
}
