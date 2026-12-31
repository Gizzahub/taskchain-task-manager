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

func TestWorkViewDVAHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"work", "--help"}, {"work", "refresh", "--help"}, {"work", "forget", "--help"}} {
		code, out, diag := runTaskOut(t, args...)
		if code != 0 || diag != "" {
			t.Fatalf("%v: exit %d, stderr %q", args, code, diag)
		}
		for _, want := range []string{
			"refresh [--mode blocking] [--card ID]",
			"refresh --mode non-blocking [--card ID] [--request ID]",
			"forget --card ID --request ID [--mode blocking|non-blocking]",
			"default mode is blocking", "pending CI", "task board --work --json",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: missing %q in %q", args, want, out)
			}
		}
	}
}

func TestWorkViewSessionHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "../invalid")
	for _, flag := range []string{"--help", "-h"} {
		code, out, diag := runTaskOut(t, "work", "session", flag)
		if code != 0 || diag != "" {
			t.Fatalf("%s: exit %d, stderr %q", flag, code, diag)
		}
		for _, want := range []string{
			"task work session [--json]",
			"TASKS_DIR (default: tasks) in the current checkout",
			"Confirm the project's board and revision",
			"+N counts items without a displayed ID",
			"A tasks directory alone does not establish board adoption",
			"An empty result", "Open cards may still exist",
			"task discover --tracker unknown --json",
			"For a confirmed local board:", "task board --work --json",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: missing %q in %q", flag, want, out)
			}
		}
	}
	for _, args := range [][]string{{"--wrong"}, {"--help", "--json"}, {"-h", "extra"}} {
		code, out, diag := runTaskOut(t, append([]string{"work", "session"}, args...)...)
		if code != 2 || out != "" || !strings.Contains(diag, "usage:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, diag)
		}
	}
}

func TestWorkViewEmptySession(t *testing.T) {
	for _, tc := range []struct {
		name     string
		withTodo bool
	}{
		{"empty board", false},
		{"ordinary todo", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("TASKS_DIR", "board")
			if err := os.Mkdir("board", 0755); err != nil {
				t.Fatal(err)
			}
			if tc.withTodo {
				writeCardFile(t, "board/todo/001-example.md", "---\nid: TASK-001\ntitle: Example\n---\n")
			}
			before := worktreeFiles(t)
			read := func(args ...string) []struct{ ID, State string } {
				t.Helper()
				var out, diag bytes.Buffer
				if code := runTask(args, &out, &diag); code != 0 {
					t.Fatalf("%v: %s", args, diag.String())
				}
				var result struct {
					OutputVersion int
					Work          []struct{ ID, State string }
				}
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.OutputVersion != 1 || result.Work == nil {
					t.Fatalf("%v: expected version 1 with a work array, got %s", args, out.String())
				}
				return result.Work
			}
			if rows := read("work", "session", "--json"); len(rows) != 0 {
				t.Fatalf("unexpected session rows: %+v", rows)
			}
			rows := read("board", "--work", "--json")
			if tc.withTodo {
				if len(rows) != 1 || rows[0].ID != "TASK-001" || rows[0].State != "todo" {
					t.Fatalf("expected ordinary todo on board: %+v", rows)
				}
			} else if len(rows) != 0 {
				t.Fatalf("unexpected board rows: %+v", rows)
			}
			assertSameFiles(t, before, worktreeFiles(t))
		})
	}
}

func TestWorkViewDVACommand(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("TASKS_DIR", "board")
	t.Setenv("TASKCHAIN_WORK_REPOSITORY", "demo")
	writeCardFile(t, "board/review/007-ready.md", "---\nid: TASK-007\ntitle: Check\n---\n")
	initGitRepo(t)
	gitRun(t, nil, "branch", "sample-head")
	gitRun(t, nil, "branch", "sample-base")
	// An isolated executable serves synthetic show and result records only.
	bin := t.TempDir()
	stub := filepath.Join(bin, "dva")
	if err := os.WriteFile(stub, []byte(`#!/bin/sh
set -eu
case "$*" in
 "ci queue show 20260101T123456Z-0123abcd --with-binding --json")
 sha=$(git rev-parse HEAD)
 dir=$(git rev-parse --path-format=absolute --git-common-dir)
 echo "{\"version\":2,\"request_id\":\"$4\",\"exit_code\":0,\"profile\":\"commit\",\"state\":\"pass\",\"attempts\":1,\"binding\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"receipt\":\"/ci/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.json\",\"common_dir\":\"$dir\",\"top\":\"/sample\",\"root\":\"/sample\",\"rel_path\":\".\",\"head\":\"$sha\",\"base\":\"$sha\"}"
 ;;
 "ci queue result 20260101T123456Z-0123abcd --json")
 echo '{"version":1,"request_id":"20260101T123456Z-0123abcd","binding":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","attempt":1,"attempt_id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","outcome":"succeeded"}'
 ;;
 *) exit 9 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	call := func(ok bool, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		code := runTask(args, &out, &diag)
		if (code == 0) != ok || (!ok && out.Len() != 0) {
			t.Fatalf("%v: %d %s %s", args, code, out.String(), diag.String())
		}
		return out.String()
	}
	call(true, "work", "track-dva", "--card", "TASK-007", "--request", "20260101T123456Z-0123abcd", "--profile", "commit", "--head-ref", "refs/heads/sample-head", "--base-ref", "refs/heads/sample-base", "--owner", "team", "--next", "review")
	before := worktreeFiles(t)
	if out := call(true, "work", "session"); out != "Task work: ready-to-resume=1 [TASK-007]\n" {
		t.Fatal(out)
	}
	assertSameFiles(t, before, worktreeFiles(t))
	call(false, "work", "session", "--wrong")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if out := call(true, "work", "session", "--json"); !strings.Contains(out, `"state":"unknown"`) {
		t.Fatal(out)
	}
	if out := call(true, "board"); !strings.Contains(out, "[ready-to-resume] TASK-007") {
		t.Fatal(out)
	}
	call(false, "work", "refresh")
	if out := call(true, "board"); !strings.Contains(out, "[unknown] TASK-007") {
		t.Fatal(out)
	}
	call(true, "work", "forget", "--card", "TASK-007", "--request", "20260101T123456Z-0123abcd")
	call(false, "work", "track-dva", "--card", "TASK-007")
	call(false, "work", "refresh", "--request", "unexpected")
}
