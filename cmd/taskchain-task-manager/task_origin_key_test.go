package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestTaskOriginKeyLookup(t *testing.T) {
	t.Chdir(t.TempDir())
	writeCardFile(t, "tasks/todo/001-probe.md", strings.Replace(probeCard("P2"), "id: TASK-001", "id: TASK-001\norigin-key: \"a/b\"", 1))
	writeCardFile(t, "tasks/archive/done/002-old.md", "---\nid: ISSUE-002\norigin-key: a/b\n---\n")
	writeCardFile(t, "tasks/_archive/003-older.md", "---\nid: TASK-003\nstatus: done\norigin-key: a/b\n---\n")
	code, out, diag := runTaskOut(t, "list", "--origin-key", "a/b", "--json")
	want := `[{"id":"TASK-003","path":"tasks/_archive/003-older.md","status":"done"},{"id":"ISSUE-002","path":"tasks/archive/done/002-old.md","status":"done"},{"id":"TASK-001","path":"tasks/todo/001-probe.md","status":"pending"}]`
	if code != 0 || strings.TrimSpace(out) != want || diag != "" {
		t.Fatalf("lookup: %d %q %q", code, out, diag)
	}
	code, out, diag = runTaskOut(t, "list", "--origin-key", "A/b", "--json")
	if code != 0 || strings.TrimSpace(out) != "[]" || diag != "" {
		t.Fatalf("empty lookup: %d %q %q", code, out, diag)
	}
	code, out, diag = runTaskOut(t, "new", "task", "--origin-key", "a/b", "--title", "Another task")
	if code != 2 || out != "" || !strings.Contains(diag, "carried by 3 cards") {
		t.Fatalf("duplicate create: %d %q %q", code, out, diag)
	}
	if err := os.Symlink("missing", "tasks/todo/002-unreadable.md"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"list", "--origin-key", "a/b", "--json"},
		{"new", "task", "--origin-key", "new", "--title", "Another task"},
	} {
		code, out, diag = runTaskOut(t, args...)
		if code == 0 || out != "" || !strings.Contains(diag, "symlink") {
			t.Fatalf("partial read: %d %q %q", code, out, diag)
		}
	}
}

func TestTaskOriginKeyFlagRefusals(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"list", "--origin-key", "a", "--json", "--summary"},
		{"list", "--origin-key", "a", "--json", "--kind", "task"},
		{"list", "--origin-key", "a", "--origin-key", "b", "--json"},
		{"list", "--origin-key", "--json"},
		{"new", "task", "--title", "Once", "--origin-key", ""},
		{"new", "task", "--title", "Once", "--origin-key", "a", "--origin-key", "b"},
		{"new", "task", "--title", "Once", "--origin-key", "a b"},
	} {
		code, out, diag := runTaskOut(t, args...)
		if code != 2 || out != "" || !strings.Contains(diag, "--origin-key") {
			t.Errorf("%v: %d %q %q", args, code, out, diag)
		}
	}
}

func TestTaskNewOriginKeyJSONAndReplay(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("tasks", 0755); err != nil {
		t.Fatal(err)
	}
	args := []string{"new", "task", "--title", "Once", "--origin-key", "null", "--json"}
	for _, existing := range []bool{false, true} {
		code, out, diag := runTaskOut(t, args...)
		var result struct {
			ID       string
			Existing *bool
			Valid    bool
			Errors   []string
			Warnings []string
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil || code != 0 || result.ID != "TASK-001" ||
			result.Existing == nil || *result.Existing != existing || !result.Valid || result.Errors == nil || result.Warnings == nil {
			t.Fatalf("existing=%v: %d %q %q (%v)", existing, code, out, diag, err)
		}
	}
	code, out, diag := runTaskOut(t, args[:len(args)-1]...)
	if code != 0 || !strings.Contains(out, "✅ Exists tasks/todo/001-once.md (TASK-001): origin-key already on the board; nothing created") {
		t.Fatalf("replay: %d %q %q", code, out, diag)
	}
}

func TestTaskNewOriginKeyReplayKeepsValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	initGitRepo(t)
	if err := os.Mkdir("tasks", 0755); err != nil {
		t.Fatal(err)
	}
	for _, existing := range []bool{false, true} {
		code, out, diag := runTaskOut(t, "new", "task", "--title", "Once", "--origin-key", "a/b", "--criterion", "Ready | verify: `test -d .`", "--json")
		var got struct {
			Existing bool
			Valid    bool
			Errors   []string
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 1 || got.Existing != existing || got.Valid || !strings.Contains(strings.Join(got.Errors, " "), "Criterion already passes") {
			t.Fatalf("existing=%v: %d %s %s", existing, code, out, diag)
		}
	}
}
