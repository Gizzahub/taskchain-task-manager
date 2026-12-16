package taskflow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
)

func TestWorkViewSessionObservation(t *testing.T) {
	ctx := context.Background()
	root, track := workFixture(t)
	outcome := dvaqueue.Result{Attempt: 1, Status: "pending"}
	var during func()
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		if during != nil {
			during()
		}
		return outcome, nil
	}
	if err := updateDVAWork(ctx, root, track, lookup); err != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context, want string) {
		t.Helper()
		rows, err := sessionWork(ctx, root, lookup)
		if err != nil || len(rows) != 1 || rows[0].State != want {
			t.Fatalf("want %s, got %+v %v", want, rows, err)
		}
	}
	outcome.Status = "satisfied"
	check(ctx, "ready-to-resume")
	checkWait(t, root, "waiting")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	during = func() { t.Fatal("unexpected queue lookup") }
	check(canceled, "unknown")
	during = func() {
		dir := filepath.Join(root, "tasks", "suspended")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(root, "tasks", "doing", "001-card.md"), filepath.Join(dir, "001-card.md")); err != nil {
			t.Fatal(err)
		}
	}
	check(ctx, "suspended")
	during = func() { t.Fatal("paused work was queried") }
	check(ctx, "suspended")
}

func TestWorkViewSessionReplacedWait(t *testing.T) {
	root, track := workFixture(t)
	ctx := context.Background()
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	if err := updateDVAWork(ctx, root, track, lookup); err != nil {
		t.Fatal(err)
	}
	rows, err := sessionWork(ctx, root, func(ctx context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		forget := DVAWork{Action: "forget", Card: track.Card, Request: track.Request}
		if err := updateDVAWork(ctx, root, forget, nil); err != nil {
			t.Fatal(err)
		}
		return lookup(ctx, q)
	})
	if err == nil || len(rows) != 0 {
		t.Fatalf("obsolete result: %+v %v", rows, err)
	}
}

func TestWorkViewSessionSummary(t *testing.T) {
	var out strings.Builder
	if err := RenderSessionSummary(&out, nil); err != nil || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
	rows := []Work{{State: "waiting", ID: "TASK-001\nextra"}, {State: "doing"}, {State: "unknown", ID: "TASK-009", Next: "private"}}
	for _, id := range []string{"TASK-002", "TASK-003", "TASK-004", "TASK-005"} {
		rows = append(rows, Work{ID: id, State: "ready-to-resume", Title: "private"})
	}
	if err := RenderSessionSummary(&out, rows); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Task work: ready-to-resume=4 [TASK-002, TASK-003, TASK-004]; unknown=1 [TASK-009]; waiting=1\n" {
		t.Fatal(out.String())
	}
}

func TestWorkViewSessionGitDeadline(t *testing.T) {
	root, track := workFixture(t)
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	if err := updateDVAWork(context.Background(), root, track, lookup); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := `#!/bin/sh
case " $* " in
  *" $SLOW_ARG "*) echo started > "$MARKER"; exec sleep 4 ;;
esac
exec "$REAL_GIT" "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REAL_GIT", git)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, arg := range []string{"ls-files", "--git-common-dir"} {
		t.Run(arg, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "started")
			t.Setenv("MARKER", marker)
			t.Setenv("SLOW_ARG", arg)
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			start := time.Now()
			rows, err := sessionWork(ctx, root, lookup)
			if _, statErr := os.Stat(marker); statErr != nil {
				t.Fatal(statErr)
			}
			if elapsed := time.Since(start); elapsed >= 1500*time.Millisecond || ctx.Err() != context.DeadlineExceeded || err != nil || len(rows) != 1 || rows[0].State != "unknown" {
				t.Fatalf("delayed Git: %v, rows %+v, err %v", elapsed, rows, err)
			}
		})
	}
}
