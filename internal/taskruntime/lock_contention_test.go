package taskruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// contendedWorld holds the mutation lock under a scripted pid. probe runs each
// time a command asks whether that pid is alive, so a test can change the lock
// at an exact point without sleeping.
func contendedWorld(t *testing.T, probe func(call int, lockPath string) bool) (*endWorld, *Service, string) {
	t.Helper()
	w := newEndWorld(t)
	admin := "schema-version: 3\nrepository-id: sample-repo\nworktree-roots:\n  testhost: " + filepath.Dir(w.worktree) +
		"\nintegration-provider: gz-git\nintegration-network-policy: allow\nexecution-administrators:\n  - {actor: tester, host: testhost, kind: agent}\n"
	if err := os.WriteFile(filepath.Join(w.root, ConfigFile), []byte(admin), 0o644); err != nil {
		t.Fatal(err)
	}
	path := newStateStore(w.common).lockPath()
	body := fmt.Sprintf("pid=4242 host=%s created=2026-10-11T00:59:00Z\n", lockHost())
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := pidRunning
	t.Cleanup(func() { pidRunning = orig })
	calls := 0
	pidRunning = func(int) bool {
		calls++
		return probe(calls, path)
	}
	svc := w.service()
	svc.runner = w.readyRunner()
	return w, svc, body
}

func TestContentionTimeoutNamesHolderAndSafeRerun(t *testing.T) {
	ctx := context.Background()
	commands := map[string]func(*Service) (Response, int){
		"start":   func(s *Service) (Response, int) { return s.Start(ctx, "sample-task", TypeFeat, true), 1 },
		"finish":  func(s *Service) (Response, int) { return s.Finish(ctx, "sample-task") },
		"recover": func(s *Service) (Response, int) { return s.Recover(ctx, "sample-task") },
		"abort":   func(s *Service) (Response, int) { return s.Abort(ctx, "sample-task", "") },
		"discard": func(s *Service) (Response, int) { return s.Discard(ctx, "sample-task", "gone", "") },
		"settle":  func(s *Service) (Response, int) { return s.Settle(ctx, "sample-task") },
		"close":   func(s *Service) (Response, int) { return s.Close(ctx, "sample-task", "gone") },
	}
	for name, call := range commands {
		t.Run(name, func(t *testing.T) {
			w, svc, body := contendedWorld(t, func(int, string) bool { return true })
			svc.WithContentionWait(20 * time.Millisecond)
			if name == "settle" {
				// Settle refuses an existing worktree before it locks.
				if err := os.RemoveAll(w.worktree); err != nil {
					t.Fatal(err)
				}
			}
			executions, receipts := w.executions(), w.receipts()
			res, code := call(svc)
			if code != 1 || res.Status != StatusBlocked || !strings.Contains(res.Reason, "task runtime mutation lock exists") || !strings.Contains(res.Reason, "waited 20ms for pid 4242") {
				t.Fatalf("code=%d response=%+v", code, res)
			}
			if res.Lock == nil || res.Lock.PID != 4242 || res.Lock.Host != lockHost() || res.Lock.Reclaimable {
				t.Fatalf("holder=%+v", res.Lock)
			}
			if !strings.Contains(res.NextAction, "changed nothing; run the same command again") || strings.Contains(res.NextAction, "remove") || strings.Contains(res.NextAction, "delete") {
				t.Fatalf("next=%q", res.NextAction)
			}
			if mustText(t, newStateStore(w.common).lockPath()) != body || w.executions() != executions || w.receipts() != receipts {
				t.Fatal("refused command changed the lock or the ledger")
			}
		})
	}
}

func TestContentionReleasedWithinBoundSucceeds(t *testing.T) {
	for _, mode := range []string{"released", "holder died"} {
		t.Run(mode, func(t *testing.T) {
			w, svc, _ := contendedWorld(t, func(call int, path string) bool {
				switch {
				case call == 1:
					return true
				case mode == "holder died":
					return false
				case call == 2:
					if err := os.Remove(path); err != nil {
						t.Error(err)
					}
				}
				return true
			})
			res, code := svc.Abort(context.Background(), "sample-task", "")
			if code != 0 || res.Status != StatusAborted || res.Lock != nil {
				t.Fatalf("code=%d response=%+v", code, res)
			}
			if _, err := os.Stat(newStateStore(w.common).lockPath()); !os.IsNotExist(err) {
				t.Fatalf("lock remains: %v", err)
			}
		})
	}
}

func TestContentionStartCanceledAfterFirstAcquisitionAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, svc, body := contendedWorld(t, func(call int, _ string) bool {
		if call == 2 { // start preflight, then the first acquisition
			cancel()
		}
		return true
	})
	before := w.executions()
	res := svc.Start(ctx, "sample-task", TypeFeat, true)
	if res.Status != StatusBlocked || !strings.Contains(res.Reason, "canceled") || res.Lock == nil || res.Lock.PID != 4242 {
		t.Fatalf("missing cancellation or holder: %+v", res)
	}
	if mustText(t, newStateStore(w.common).lockPath()) != body || w.executions() != before {
		t.Fatal("canceled start changed the lock or execution")
	}
}

func TestContentionCancellationLeavesHolder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, svc, body := contendedWorld(t, func(int, string) bool {
		cancel()
		return true
	})
	receipts := w.receipts()
	res, code := svc.Abort(ctx, "sample-task", "")
	if code != 1 || !strings.Contains(res.Reason, "canceled") || !strings.Contains(res.NextAction, "run the same command again") {
		t.Fatalf("code=%d response=%+v", code, res)
	}
	if mustText(t, newStateStore(w.common).lockPath()) != body || w.receipts() != receipts {
		t.Fatal("canceled wait changed the lock or the ledger")
	}
}

func TestContentionDoesNotWaitForReclaimFailure(t *testing.T) {
	w, svc, _ := contendedWorld(t, func(int, string) bool { return false })
	if err := os.WriteFile(newStateStore(w.common).guardPath(), []byte("held\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.WithContentionWait(time.Hour)
	res, code := svc.Abort(context.Background(), "sample-task", "")
	if code != 1 || !strings.Contains(res.Reason, "reclaim is in progress or was interrupted") || res.Lock != nil || strings.Contains(res.NextAction, "same command") {
		t.Fatalf("code=%d response=%+v", code, res)
	}
}

func TestSlowLockAcquisitionDoesNotReportContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), defaultContentionWait)
		defer cancel()
		released := false
		unlock, err := waitForLock(ctx, contentionPoll, func() (func() error, error) {
			// Model a successful store call that returns after the wait budget.
			<-ctx.Done()
			return func() error {
				released = true
				return nil
			}, nil
		})
		if unlock != nil || !released || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errMutationLockExists) {
			t.Fatalf("unlock returned=%v released=%v err=%v", unlock != nil, released, err)
		}
		res := (&Service{}).lockRefusal(context.Background(), stateStore{}, "sample-task", err, "inspect storage")
		if res.Status != StatusBlocked || res.Lock != nil || !strings.Contains(res.Reason, "deadline exceeded") || strings.Contains(res.Reason, "lock exists") || strings.Contains(res.Reason, "holder") {
			t.Fatalf("slow acquisition reported contention: %+v", res)
		}
	})
}

func TestContentionCancellationPreservesReleaseFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		attempts, releases := 0, 0
		unlock, err := waitForLock(ctx, contentionPoll, func() (func() error, error) {
			attempts++
			if attempts == 1 {
				return nil, errMutationLockExists
			}
			cancel()
			return func() error {
				releases++
				return fmt.Errorf("%w: %w", errMutationLockRelease, os.ErrPermission)
			}, nil
		})
		if unlock != nil || attempts != 2 || releases != 1 || !errors.Is(err, context.Canceled) ||
			!errors.Is(err, errMutationLockExists) || !errors.Is(err, os.ErrPermission) {
			t.Fatalf("attempts=%d releases=%d err=%v", attempts, releases, err)
		}
		res := (&Service{}).mutationLockRefusal(ctx, stateStore{}, "sample-task", err)
		if !strings.Contains(res.Reason, "canceled") || !strings.Contains(res.Reason, "release failed") ||
			strings.Contains(res.NextAction, "again") {
			t.Fatalf("unsafe cancellation response: %+v", res)
		}
	})
}

func TestContentionCancellationPreservesAcquisitionFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	unlock, err := waitForLock(ctx, contentionPoll, func() (func() error, error) {
		cancel()
		return nil, os.ErrPermission
	})
	if unlock != nil || !errors.Is(err, context.Canceled) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("acquisition error = %v", err)
	}
	res := (&Service{}).mutationLockRefusal(ctx, stateStore{}, "sample-task", err)
	if !strings.Contains(res.Reason, os.ErrPermission.Error()) || strings.Contains(res.NextAction, "again") {
		t.Fatalf("unsafe acquisition response: %+v", res)
	}
}

func TestContentionDoesNotRetryFailedCleanup(t *testing.T) {
	attempts := 0
	unlock, err := waitForLock(context.Background(), contentionPoll, func() (func() error, error) {
		attempts++
		if attempts > 1 {
			t.Fatal("failed cleanup retried")
		}
		return nil, errors.Join(errMutationLockExists, errMutationLockRelease)
	})
	if unlock != nil || !errors.Is(err, errMutationLockExists) || !errors.Is(err, errMutationLockRelease) {
		t.Fatalf("cleanup failure lost: %v", err)
	}
}

func TestStartInventoryDuringContention(t *testing.T) {
	for _, tc := range []struct {
		name       string
		releaseAt  int
		noLock     bool
		deadOwner  bool
		listFailed bool
		wantHolder string
	}{
		{name: "release during diagnosis", releaseAt: 1, wantHolder: "self"},
		{name: "release during acquisition", releaseAt: 2, wantHolder: "self"},
		{name: "failure after acquisition", releaseAt: 2, listFailed: true, wantHolder: "self"},
		{name: "failure without contention", noLock: true, listFailed: true, wantHolder: "none"},
		{name: "failure with reclaimable lock", deadOwner: true, listFailed: true, wantHolder: "dead"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, svc, body := contendedWorld(t, func(call int, path string) bool {
				if call == tc.releaseAt {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				return !tc.deadOwner
			})
			path := newStateStore(w.common).lockPath()
			if tc.noLock {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			var holders []string
			runner := svc.runner
			svc.runner = scriptRunner{fn: func(ctx context.Context, req CommandRequest) (CommandResult, error) {
				if req.Command != "wt" || !containsArg(req.Args, "list") {
					return runner.Run(ctx, req)
				}
				lock, err := os.ReadFile(path)
				switch {
				case errors.Is(err, os.ErrNotExist):
					holders = append(holders, "none")
				case err != nil:
					t.Fatal(err)
				case string(lock) == body && tc.deadOwner:
					holders = append(holders, "dead")
				case string(lock) == body:
					holders = append(holders, "other")
					return CommandResult{ExitCode: 1, Stderr: "worktree creation in progress"}, nil
				case strings.HasPrefix(string(lock), fmt.Sprintf("pid=%d host=%s ", os.Getpid(), lockHost())):
					holders = append(holders, "self")
				default:
					t.Fatalf("unexpected lock: %q", lock)
				}
				if tc.listFailed {
					return CommandResult{ExitCode: 1, Stderr: "inventory unavailable"}, nil
				}
				return runner.Run(ctx, req)
			}}
			executions, receipts := w.executions(), w.receipts()
			res := svc.Start(context.Background(), "sample-task", TypeFeat, true)
			if len(holders) != 1 || holders[0] != tc.wantHolder {
				t.Fatalf("inventory holders=%v, want [%s], response=%+v", holders, tc.wantHolder, res)
			}
			if tc.listFailed {
				if res.Status != StatusBlocked || !strings.Contains(res.Reason, "worktrunk list failed: inventory unavailable") {
					t.Fatalf("inventory failure lost: %+v", res)
				}
			} else if res.Status != StatusActive || res.Execution == nil || res.Execution.Branch != w.branch {
				t.Fatalf("resume failed: %+v", res)
			}
			if w.executions() != executions || w.receipts() != receipts {
				t.Fatal("start changed the ledger")
			}
			if tc.deadOwner {
				if mustText(t, path) != body {
					t.Fatal("preflight changed the reclaimable lock")
				}
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("lock remains: %v", err)
			}
		})
	}
}

// The doctor probe is call 1 and the first acquisition probe is call 2.
// A release at either point requires a fresh check under the acquired lock.
func TestStartRepeatsPreflightAfterWaiting(t *testing.T) {
	for _, releaseAt := range []int{1, 2} {
		for _, broken := range []bool{false, true} {
			t.Run(fmt.Sprintf("release at %d/config broken %v", releaseAt, broken), func(t *testing.T) {
				var w *endWorld
				var svc *Service
				w, svc, _ = contendedWorld(t, func(call int, path string) bool {
					if call != releaseAt {
						return true
					}
					if broken {
						if err := os.WriteFile(filepath.Join(w.root, ConfigFile), []byte("schema-version: ["), 0o644); err != nil {
							t.Error(err)
						}
					}
					if err := os.Remove(path); err != nil {
						t.Error(err)
					}
					return true
				})
				before := w.executions()
				want := StatusActive
				if broken {
					want = StatusBlocked
				}
				if res := svc.Start(context.Background(), "sample-task", TypeFeat, true); res.Status != want {
					t.Fatalf("want %s, response=%+v", want, res)
				}
				if w.executions() != before {
					t.Fatal("start changed the recorded execution")
				}
				if _, err := os.Stat(newStateStore(w.common).lockPath()); !os.IsNotExist(err) {
					t.Fatalf("lock remains: %v", err)
				}
			})
		}
	}
}
