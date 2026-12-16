package taskflow

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
)

func workFixture(t *testing.T) (string, DVAWork) {
	t.Helper()
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_WORK_REPOSITORY", "demo")
	root := t.TempDir()
	if err := writeFileForTest(root, "tasks/doing/001-card.md", []byte("---\nid: TASK-001\ntitle: board\n---\n")); err != nil {
		t.Fatal(err)
	}
	gitInitForTest(t, root)
	gitAt(t, root, "branch", "sample-candidate")
	gitAt(t, root, "branch", "sample-target")
	return root, DVAWork{Action: "track-dva", Card: "TASK-001", Request: "20260101T123456Z-0123abcd", Profile: "commit", HeadRef: "refs/heads/sample-candidate", BaseRef: "refs/heads/sample-target", Owner: "operator", Next: "review"}
}

func checkWait(t *testing.T, root, state string) {
	t.Helper()
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := WorkView(root, cards, time.Now())
	if err != nil || len(rows) != 1 || rows[0].State != state {
		t.Fatalf("want %s, got %+v %v", state, rows, err)
	}
}

func TestWorkViewPublishAndRefresh(t *testing.T) {
	root, track := workFixture(t)
	ctx := context.Background()
	refresh := DVAWork{Action: "refresh"}
	result := dvaqueue.Result{Attempt: 1, Status: "pending"}
	var failure error
	lookup := func(ctx context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		if q.Request != track.Request || q.Profile != "commit" || q.Head != strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD")) || q.Base != q.Head {
			t.Fatalf("bad query: %+v", q)
		}
		checkWait(t, root, "unknown")
		if err := updateDVAWork(ctx, root, refresh, nil); err == nil || !strings.Contains(err.Error(), "work view lock") {
			t.Fatalf("concurrent update: %v", err)
		}
		return result, failure
	}
	run := func(o DVAWork, state string, wantErr bool) {
		t.Helper()
		if err := updateDVAWork(ctx, root, o, lookup); (err != nil) != wantErr {
			t.Fatalf("%s error: %v", o.Action, err)
		}
		checkWait(t, root, state)
	}
	run(track, "waiting", false)
	result = dvaqueue.Result{Attempt: 2, Status: "satisfied"}
	run(refresh, "ready-to-resume", false)
	failure = errors.New("lost response")
	run(refresh, "unknown", true)
	failure = nil
	result.Attempt = 1
	run(track, "unknown", true)
	result = dvaqueue.Result{Attempt: 2, Status: "failed"}
	run(refresh, "blocked", false)
	old := track.Request
	track.Request = "20260101T123457Z-0123abcd"
	run(track, "blocked", true)
	track.Replace = old
	result = dvaqueue.Result{Attempt: 1, Status: "pending"}
	run(track, "waiting", false)
	run(DVAWork{Action: "forget", Card: track.Card, Request: old}, "waiting", true)
	run(DVAWork{Action: "forget", Card: track.Card, Request: track.Request}, "doing", false)
}

func TestWorkViewRefreshMovedRefAndCard(t *testing.T) {
	for _, changed := range []string{"target", "candidate", "card"} {
		t.Run(changed, func(t *testing.T) {
			root, track := workFixture(t)
			lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
				return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
			}
			if err := updateDVAWork(context.Background(), root, track, lookup); err != nil {
				t.Fatal(err)
			}
			if changed == "card" {
				if err := writeFileForTest(root, "tasks/doing/001-card.md", []byte("---\nid: TASK-001\ntitle: edited\n---\n")); err != nil {
					t.Fatal(err)
				}
			} else {
				gitAt(t, root, "commit", "--allow-empty", "-qm", "new target")
				gitAt(t, root, "update-ref", "refs/heads/sample-"+changed, "HEAD")
			}
			if err := updateDVAWork(context.Background(), root, DVAWork{Action: "refresh"}, lookup); err == nil {
				t.Fatal("accepted changed inputs")
			}
			checkWait(t, root, "unknown")
		})
	}
}

func TestWorkViewRefusesForeignData(t *testing.T) {
	root, track := workFixture(t)
	p := "tasks/.ce/work-view.yaml"
	for _, raw := range []string{"version: 1\nrepository: demo\nwaits: []\n", "version: 2\nprovider: dva/queue\nrepository: another\nwaits: []\n", "broken"} {
		if err := writeFileForTest(root, p, []byte(raw)); err != nil {
			t.Fatal(err)
		}
		if err := updateDVAWork(context.Background(), root, track, nil); err == nil {
			t.Fatal("overwrote foreign view")
		}
		if data, err := os.ReadFile(filepath.Join(root, p)); err != nil || !bytes.Equal(data, []byte(raw)) {
			t.Fatal("changed view", err)
		}
	}
	if err := os.Remove(filepath.Join(root, p)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "tasks/doing/001-card.md"), filepath.Join(root, p)); err != nil {
		t.Fatal(err)
	}
	if err := updateDVAWork(context.Background(), root, track, nil); err == nil {
		t.Fatal("followed link")
	}
}

func TestWorkViewRejectsStagingDuringObservation(t *testing.T) {
	root, track := workFixture(t)
	// Model a checkout that tracks the file regardless of host-wide excludes.
	gitAt(t, root, "config", "--local", "core.excludesFile", os.DevNull)
	const path = "tasks/.ce/work-view.yaml"
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		gitAt(t, root, "add", "--", path)
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	err := updateDVAWork(context.Background(), root, track, lookup)
	if err == nil || !strings.Contains(err.Error(), "tracked work view") {
		t.Fatalf("staging during observation: %v", err)
	}
	if diff := gitAt(t, root, "diff", "--", path); diff != "" {
		t.Fatalf("changed staged view: %s", diff)
	}
	checkWait(t, root, "unknown")
}
