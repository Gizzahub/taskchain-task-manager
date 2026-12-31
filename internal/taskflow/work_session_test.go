package taskflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	if out.String() != "Task work: ready-to-resume=4 [TASK-002, TASK-003, TASK-004, +1]; unknown=1 [TASK-009]; waiting=1 [+1]\n" {
		t.Fatal(out.String())
	}
}

func TestWorkViewSessionOmissions(t *testing.T) {
	rows := []Work{{State: "blocked", ID: "bad] text"}}
	for _, id := range []string{"TASK-001", "TASK-002", "TASK-003"} {
		rows = append(rows, Work{ID: id, State: "blocked"}, Work{ID: id, State: "waiting"})
	}
	rows = append(rows, Work{State: "blocked", ID: "TASK-004"})
	var out strings.Builder
	if err := RenderSessionSummary(&out, rows); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Task work: blocked=5 [TASK-001, TASK-002, TASK-003, +2]; waiting=3 [TASK-001, TASK-002, TASK-003]\n" {
		t.Fatal(out.String())
	}
}

func TestWorkViewSessionGitCancellation(t *testing.T) {
	root, track := workFixture(t)
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	if err := updateDVAWork(context.Background(), root, track, lookup); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "tasks", ".ce", "work-view.yaml")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, ok := gitCommonDirContext(ctx, root); !ok {
		t.Fatal("expected a Git common directory")
	}
	if err := checkUntrackedWorkContext(ctx, root, path); err != nil {
		t.Fatal(err)
	}

	// Cancel while the provider is returning success. Even a cached success
	// cannot qualify if Git cannot confirm the inputs after this call.
	rows, err := sessionWork(ctx, root, func(ctx context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		cancel()
		return lookup(ctx, q)
	})
	if ctx.Err() != context.Canceled || err != nil || len(rows) != 1 || rows[0].State != "unknown" {
		t.Fatalf("canceled lookup: rows %+v, err %v, context %v", rows, err, ctx.Err())
	}
	if _, ok := gitCommonDirContext(ctx, root); ok {
		t.Fatal("Git common directory lookup ignored cancellation")
	}
	if err := checkUntrackedWorkContext(ctx, root, path); err == nil {
		t.Fatal("index lookup ignored cancellation")
	}
	checkWait(t, root, "ready-to-resume")
}

func TestWorkViewSessionSupersededRemainsUnknown(t *testing.T) {
	root, track := workFixture(t)
	ctx := context.Background()
	pending := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{Attempt: 1, Status: "pending"}, nil
	}
	if err := updateDVAWork(ctx, root, track, pending); err != nil {
		t.Fatal(err)
	}
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{}, &dvaqueue.SupersededError{Request: "20260101T123457Z-0123abcd", State: "pass"}
	}
	rows, err := sessionWork(ctx, root, lookup)
	if err != nil || len(rows) != 1 || rows[0].State != "unknown" || rows[0].Detail != "superseded by 20260101T123457Z-0123abcd (reported state: pass)" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
}
