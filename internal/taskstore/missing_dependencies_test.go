package taskstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestClaimAfterPrerequisiteRemoval(t *testing.T) {
	t.Parallel()
	root := claimBoard(t)
	path := filepath.Join(root, "todo/TASK-1.md")
	raw := "---\nid: TASK-1\ntitle: Agent\nallowed-paths: [src/app.go]\ndepends-on: [TASK-002, TASK-3]\n---\n"
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	before := boardBytes(t, root)
	q, err := Queue(root)
	if err != nil || len(q.AgentRunnable) != 1 {
		t.Fatalf("queue=%+v err=%v", q, err)
	}
	data, err := json.Marshal(q.AgentRunnable[0])
	if err != nil || !strings.Contains(string(data), `"nonBlockingMissingDependencies":["TASK-002","TASK-3"]`) ||
		!strings.Contains(string(data), `"dependsOn":[]`) {
		t.Fatalf("queue item=%s err=%v", data, err)
	}
	entries, err := List(root)
	if err != nil || len(entries) != 1 || len(entries[0].Card.DependsOn) != 2 || !reflect.DeepEqual(before, boardBytes(t, root)) {
		t.Fatalf("raw board changed: entries=%v err=%v", entries, err)
	}
	for _, req := range []CreateRequest{
		{ID: "TASK-2", Title: "reuse"},
		{ID: "TASK-4", Title: "missing", DependsOn: []string{"TASK-3"}},
	} {
		if _, err := Create(root, req); err == nil {
			t.Fatalf("invalid new reference or ID accepted: %+v", req)
		}
	}
	claim, transition := boardSessionRequest()
	if _, err := Claim(root, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := Transition(root, transition); err != nil {
		t.Fatal(err)
	}
}

func TestClaimQueueMissingIssueDependency(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "tasks")
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "issue"), 0755); err != nil {
		t.Fatal(err)
	}
	raw := "---\nid: ISSUE-3\ntitle: Urgent\nstatus: open\npriority: P0\nallowed-paths: [src/app.go]\ndepends-on: [TASK-404]\n---\n"
	if err := os.WriteFile(filepath.Join(root, "issue/p0.md"), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	q, err := Queue(root)
	if err != nil || len(q.AgentRunnable) != 1 || len(q.Runnable) != 1 {
		t.Fatalf("queue=%+v err=%v", q, err)
	}
	for _, item := range []QueueEntry{q.AgentRunnable[0], q.Runnable[0]} {
		if item.Card.ID != "ISSUE-3" || len(item.Card.DependsOn) != 0 ||
			!reflect.DeepEqual(item.NonBlockingMissingDependencies, []string{"TASK-404"}) {
			t.Fatalf("issue retained a stale blocker: %+v", item)
		}
	}
}

func TestClaimMissingDependencyBoundaries(t *testing.T) {
	t.Parallel()
	root := claimBoard(t)
	if _, err := Create(root, CreateRequest{ID: "TASK-2", Title: "live"}); err != nil {
		t.Fatal(err)
	}
	for _, deps := range []string{"TASK-3, TASK-002", "TASK-2, TASK-3", "TASK-3, TASK-003", "TASK-3, TASK-1", "TASK-3, bad"} {
		raw := "---\nid: TASK-1\ntitle: A\ndepends-on: [" + deps + "]\n---\n"
		if err := os.WriteFile(filepath.Join(root, "todo/TASK-1.md"), []byte(raw), 0644); err != nil {
			t.Fatal(err)
		}
		ready, err := Ready(root)
		if deps == "TASK-3, TASK-002" || deps == "TASK-2, TASK-3" {
			if err != nil || len(ready) != 1 || ready[0].Card.ID != "TASK-2" {
				t.Fatalf("deps=%s ready=%v err=%v", deps, ready, err)
			}
		} else if err == nil {
			t.Fatalf("accepted malformed graph: %s", deps)
		}
	}
	dir, _, j := archiveBoardFixture(t)
	if err := os.Remove(filepath.Join(dir, j.Records[0].Completion.Target)); err != nil {
		t.Fatal(err)
	}
	if _, err := Ready(dir); err == nil {
		t.Fatal("adopted archive accepted missing card")
	}
}
