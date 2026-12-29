package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

func TestStoreCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	call := func(args ...string) []byte {
		t.Helper()
		var out, diagnostics bytes.Buffer
		if code := run(args, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
			t.Fatalf("%v: code %d, %s", args, code, diagnostics.String())
		}
		if !json.Valid(out.Bytes()) {
			t.Fatalf("invalid JSON: %q", out.String())
		}
		return out.Bytes()
	}
	call("init", "--dir", dir, "--json")
	if got := call("list", "--dir", dir, "--json"); string(got) != "{\"outputVersion\":1,\"entries\":[]}\n" {
		t.Fatalf("empty: %s", got)
	}
	call("create", "--dir", dir, "--title", "Synthetic task", "--json")
	var listed struct {
		Entries []struct {
			Path string
			Card struct{ ID, Title, Status string }
		} `json:"entries"`
	}
	if err := json.Unmarshal(call("list", "--dir", dir, "--json"), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Entries) != 1 || listed.Entries[0].Card.ID != "TASK-1" || listed.Entries[0].Card.Status != "pending" {
		t.Fatalf("entries: %+v", listed.Entries)
	}
	call("show", filepath.Join(dir, filepath.FromSlash(listed.Entries[0].Path)), "--json")
	path := filepath.Join(dir, "todo", "TASK-1.md")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"create", "--dir", dir, "--title", "Overwrite", "--id", "TASK-1", "--json"}, &out, &diagnostics); code != 1 || out.Len() != 0 {
		t.Fatalf("duplicate: %d %s", code, out.String())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("duplicate changed existing task")
	}
}

func TestStoreUsageDoesNotCreate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	for _, args := range [][]string{
		{"init", "--dir", dir},
		{"create", "--dir", dir, "--json"},
		{"list", "--dir", dir, "--json", "unexpected"},
	} {
		var out, diagnostics bytes.Buffer
		if code := run(args, &out, &diagnostics); code != 2 || out.Len() != 0 {
			t.Fatalf("usage %v: %d", args, code)
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("path was created: %v", err)
	}
}

func TestStoreRejectsUnknownCommand(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := runStore([]string{"not-a-store-command", "--dir", "tasks", "--json"}, &out, &diagnostics); code != 2 {
		t.Fatalf("code = %d, want 2; stderr = %s", code, diagnostics.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", out.String())
	}
	if got, want := diagnostics.String(), "unknown store command: not-a-store-command\n"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
}

func TestStoreUnknownVerbDoesNotCreateBoard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	var out, diagnostics bytes.Buffer
	if code := runStore([]string{"not-a-store-command", "--dir", dir, "--json"}, &out, &diagnostics); code != 2 {
		t.Fatalf("code = %d, want 2; stderr = %s", code, diagnostics.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", out.String())
	}
	if got, want := diagnostics.String(), "unknown store command: not-a-store-command\n"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown verb created board: %v", err)
	}
}

func TestReadyCLIAndRepeatedDependencies(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	call := func(args ...string) []byte {
		var out, diagnostics bytes.Buffer
		if code := run(args, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
			t.Fatalf("%v: code=%d stderr=%s", args, code, diagnostics.String())
		}
		return out.Bytes()
	}
	call("init", "--dir", dir, "--json")
	call("create", "--dir", dir, "--id", "TASK-1", "--title", "Prereq", "--json")
	call("create", "--dir", dir, "--id", "TASK-2", "--title", "Dependent", "--depends-on", "TASK-1", "--json")
	created := call("create", "--dir", dir, "--id", "TASK-3", "--title", "Two prerequisites", "--depends-on", "TASK-1", "--depends-on", "TASK-2", "--json")
	var third taskstore.Entry
	if err := json.Unmarshal(created, &third); err != nil {
		t.Fatal(err)
	}
	if len(third.Card.DependsOn) != 2 || third.Card.DependsOn[0] != "TASK-1" || third.Card.DependsOn[1] != "TASK-2" {
		t.Fatalf("repeated dependencies lost: %#v", third.Card.DependsOn)
	}
	var ready struct {
		Entries []taskstore.Entry `json:"entries"`
	}
	if err := json.Unmarshal(call("ready", "--dir", dir, "--json"), &ready); err != nil {
		t.Fatal(err)
	}
	if len(ready.Entries) != 1 || ready.Entries[0].Card.ID != "TASK-1" {
		t.Fatalf("ready before move: %#v", ready)
	}
	if err := os.Mkdir(filepath.Join(dir, "done"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "todo/TASK-1.md"), filepath.Join(dir, "done/TASK-1.md")); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(call("ready", "--dir", dir, "--json"), &ready); err != nil {
		t.Fatal(err)
	}
	if len(ready.Entries) != 1 || ready.Entries[0].Card.ID != "TASK-2" {
		t.Fatalf("ready after move: %#v", ready)
	}
	empty := filepath.Join(t.TempDir(), "empty")
	call("init", "--dir", empty, "--json")
	if got := call("ready", "--dir", empty, "--json"); string(got) != "{\"outputVersion\":1,\"entries\":[]}\n" {
		t.Fatalf("unexpected output: %s", got)
	}
}

func TestCreateMissingDependencyLeavesBoardUnchanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	var out, diagnostics bytes.Buffer
	if code := run([]string{"init", "--dir", dir, "--json"}, &out, &diagnostics); code != 0 {
		t.Fatal(diagnostics.String())
	}
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"create", "--dir", dir, "--title", "bad", "--depends-on", "TASK-9", "--json"}, &out, &diagnostics); code != 1 || out.Len() != 0 {
		t.Fatalf("missing dependency: code=%d out=%s", code, out.String())
	}
	entries, err := os.ReadDir(filepath.Join(dir, "todo"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("board changed: %v", entries)
	}
}

func TestReadyRejectsMalformedDependencyInsteadOfSelectingCard(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	if err := os.MkdirAll(filepath.Join(dir, "todo"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, deps := range []string{"123", "{task: TASK-2}", "[TASK-2, null]"} {
		raw := []byte("---\nid: TASK-1\ndepends-on: " + deps + "\n---\n")
		if err := os.WriteFile(filepath.Join(dir, "todo/TASK-1.md"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		var out, diagnostics bytes.Buffer
		if code := run([]string{"ready", "--dir", dir, "--json"}, &out, &diagnostics); code != 1 || out.Len() != 0 || diagnostics.Len() == 0 {
			t.Fatalf("malformed dependencies %s: code=%d out=%s stderr=%s", deps, code, out.String(), diagnostics.String())
		}
	}
}

func TestQueueCLIIsolatesMissingScope(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	if err := taskstore.Init(dir); err != nil {
		t.Fatal(err)
	}
	write := func(path, fields string) {
		t.Helper()
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("---\n"+fields+"\n---\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	query := func() taskstore.QueueProjection {
		t.Helper()
		var out, diag bytes.Buffer
		if code := run([]string{"queue", "--dir", dir, "--json"}, &out, &diag); code != 0 || diag.Len() != 0 {
			t.Fatalf("code=%d stderr=%s", code, diag.String())
		}
		var q taskstore.QueueProjection
		if err := json.Unmarshal(out.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		return q
	}
	write("todo/a.md", "id: TASK-1")
	write("issue/b.md", "id: ISSUE-2\npriority: P0\nstatus: open\nneeds-human: true\nallowed-paths: []")
	assertScope := func(q taskstore.QueueProjection) {
		t.Helper()
		if len(q.NeedsScope) != 2 ||
			q.NeedsScope[0] != (taskstore.ScopeRequest{ID: "ISSUE-2", Path: "issue/b.md"}) ||
			q.NeedsScope[1] != (taskstore.ScopeRequest{ID: "TASK-1", Path: "todo/a.md"}) {
			t.Fatalf("scope requests = %+v", q.NeedsScope)
		}
	}
	q := query()
	assertScope(q)
	if q.Runnable == nil || q.AgentRunnable == nil || len(q.Runnable)+len(q.AgentRunnable) != 0 ||
		q.RunnableCount != 0 || q.AgentRunnableCount != 0 {
		t.Fatalf("unscoped work escaped: %+v", q)
	}
	write("todo/c.md", "id: TASK-3\nallowed-paths: [src/work.go]")
	write("todo/d.md", "id: TASK-4\nexecution-mode: external\nneeds-human: true")
	write("todo/e.md", "id: TASK-5\ndepends-on: [TASK-1]")
	q = query()
	assertScope(q)
	if q.RunnableCount != 2 || len(q.Runnable) != 2 || q.AgentRunnableCount != 1 ||
		len(q.AgentRunnable) != 1 || q.AgentRunnable[0].Card.ID != "TASK-3" || q.Runnable[1].Card.ID != "TASK-4" {
		t.Fatalf("mixed queue = %+v", q)
	}
	write("todo/f.md", "id: TASK-6\nallowed-paths: [../unsafe]")
	var out, diag bytes.Buffer
	if code := run([]string{"queue", "--dir", dir, "--json"}, &out, &diag); code != 1 || out.Len() != 0 || diag.Len() == 0 {
		t.Fatalf("unsafe path: code=%d out=%s err=%s", code, out.String(), diag.String())
	}
}

func TestQueueCLISeparatesHumanWorkAndFailsClosed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	var out, diagnostics bytes.Buffer
	if code := run([]string{"init", "--dir", dir, "--json"}, &out, &diagnostics); code != 0 {
		t.Fatal(diagnostics.String())
	}
	humanPath := filepath.Join(dir, "todo", "TASK-1.md")
	agentPath := filepath.Join(dir, "todo", "TASK-2.md")
	human := []byte("---\nid: TASK-1\nstatus: pending\nexecution-mode: external\nneeds-human: true\n---\nHuman work\n")
	agent := []byte("---\nid: TASK-2\nstatus: pending\nallowed-paths: [src/task.go]\n---\nAgent work\n")
	for path, raw := range map[string][]byte{humanPath: human, agentPath: agent} {
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(humanPath)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"queue", "--dir", dir, "--json"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("queue: code=%d stderr=%s", code, diagnostics.String())
	}
	var queue taskstore.QueueProjection
	if err := json.Unmarshal(out.Bytes(), &queue); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte(`"needsScope"`)) || queue.RunnableCount != 2 || queue.AgentRunnableCount != 1 ||
		len(queue.Runnable) != 2 || len(queue.AgentRunnable) != 1 ||
		!queue.Runnable[0].NeedsHuman || queue.Runnable[0].ExecutionMode != "external" ||
		queue.AgentRunnable[0].Card.ID != "TASK-2" || queue.AgentRunnable[0].ExecutionMode != "implementation" {
		t.Fatalf("unexpected queue: %+v", queue)
	}
	after, err := os.ReadFile(humanPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("queue changed card: %v", err)
	}
	if err := os.Remove(agentPath); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"queue", "--dir", dir, "--json"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
		t.Fatalf("human-only queue: code=%d stderr=%s", code, diagnostics.String())
	}
	if err := json.Unmarshal(out.Bytes(), &queue); err != nil ||
		queue.RunnableCount != 1 || queue.AgentRunnableCount != 0 ||
		!bytes.Contains(out.Bytes(), []byte(`"agentRunnable":[]`)) {
		t.Fatalf("human-only queue = %+v, JSON = %s, err = %v", queue, out.String(), err)
	}
	if err := os.WriteFile(humanPath, []byte("---\nid: TASK-1\nstatus: pending\nneeds-human: maybe\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diagnostics.Reset()
	if code := run([]string{"queue", "--dir", dir, "--json"}, &out, &diagnostics); code != 1 || out.Len() != 0 || diagnostics.Len() == 0 {
		t.Fatalf("malformed queue: code=%d out=%s stderr=%s", code, out.String(), diagnostics.String())
	}
}
