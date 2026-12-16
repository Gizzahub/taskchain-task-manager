package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkViewCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "board")
	for path, body := range map[string]string{
		"blocked/001-a.md":   "id: TASK-001\nblocked-reason: failed\nunblock-condition: fix applied",
		"todo/002-b.md":      "id: TASK-002\ndepends-on: [TASK-001]",
		"todo/003-c.md":      "id: TASK-003\ndepends-on: [TASK-999]",
		"suspended/004-d.md": "id: TASK-004",
		"done/005-e.md":      "id: TASK-005",
		"todo/006-f.md":      "id: TASK-006\ndepends-on: [TASK-005]",
	} {
		p := filepath.Join("board", path)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("---\n"+body+"\n---\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	before := worktreeFiles(t)
	call := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := runTask(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: %s", args, errOut.String())
		}
		return out.String()
	}
	if text := call("board"); !strings.Contains(text, "fix applied") || !strings.Contains(text, "[waiting] TASK-002") {
		t.Fatal(text)
	}
	if out := call("board", "--json"); strings.Contains(out, "ready-to-resume") || !strings.Contains(out, "\"zones\"") {
		t.Fatal(out)
	}
	var result struct{ Work []struct{ ID, State string } }
	if err := json.Unmarshal([]byte(call("board", "--work", "--json")), &result); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{"TASK-001": "blocked", "TASK-002": "waiting", "TASK-003": "unknown", "TASK-004": "suspended", "TASK-006": "todo"}
	if len(result.Work) != len(states) {
		t.Fatal(result)
	}
	for _, r := range result.Work {
		if states[r.ID] != r.State {
			t.Fatalf("unexpected row: %+v", r)
		}
	}
	assertSameFiles(t, before, worktreeFiles(t))
}
