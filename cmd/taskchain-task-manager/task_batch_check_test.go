package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskBatchCheckExitCodes(t *testing.T) {
	t.Setenv("TASKS_DIR", "tasks")
	root := t.TempDir()
	write := func(rel, content string) string {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("tasks/todo/001-a.md", "---\nid: TASK-1\ntitle: One\n---\n\n## Completion Criteria\n\n- [ ] done\n")
	body := func(units string) string {
		return `{"schema":"task-batch-proposal/1","cards":[{"id":"TASK-1","repository":"app","target":"develop"}],"units":[` + units + `]}`
	}
	good := write("good.json", body(`{"label":"one","cards":["TASK-1"]}`))
	bad := write("bad.json", body(""))
	broken := write("broken.json", "{")
	large := write("large.json", strings.Repeat(" ", maxBatchProposalBytes+1))
	t.Chdir(root)

	t.Run("equivalent board spellings", func(t *testing.T) {
		var baseline string
		for _, dir := range []string{"tasks", "./tasks", "tasks/", "././tasks//"} {
			t.Setenv("TASKS_DIR", dir)
			var out, errOut bytes.Buffer
			if code := runTask([]string{"batch-check", good, "--json"}, &out, &errOut); code != 0 || out.Len() == 0 {
				t.Fatalf("%s: exit=%d stdout=%s stderr=%s", dir, code, out.String(), errOut.String())
			}
			if baseline != "" && baseline != out.String() {
				t.Fatalf("%s: %q differs from %q", dir, out.String(), baseline)
			}
			baseline = out.String()
		}
		t.Chdir(filepath.Join(root, "tasks"))
		for _, dir := range []string{".", "./"} {
			t.Setenv("TASKS_DIR", dir)
			var out, errOut bytes.Buffer
			if code := runTask([]string{"batch-check", good, "--json"}, &out, &errOut); code != 0 || out.String() != baseline {
				t.Fatalf("%s: exit=%d stdout=%s stderr=%s", dir, code, out.String(), errOut.String())
			}
		}
	})

	t.Run("equivalent board diagnostics", func(t *testing.T) {
		type result struct {
			code           int
			stdout, stderr string
		}
		run := func(dir string, args []string) result {
			t.Setenv("TASKS_DIR", dir)
			var out, errOut bytes.Buffer
			code := runTask(args, &out, &errOut)
			return result{code, out.String(), errOut.String()}
		}
		for _, tc := range []struct {
			dependency string
			code       int
			message    string
		}{
			{"{broken: true}", 1, "dependency-invalid"},
			{"[", 2, "read frontmatter"},
		} {
			write("diagnostics/todo/001-a.md", "---\nid: TASK-1\ndepends-on: "+tc.dependency+"\n---\n")
			compare := func(dir, alias string) {
				t.Helper()
				for _, args := range [][]string{{"batch-check", good}, {"batch-check", good, "--json"}} {
					want := run(dir, args)
					diagnostic := want.stdout
					if tc.code == 2 {
						diagnostic = want.stderr
					}
					if want.code != tc.code || !strings.Contains(diagnostic, tc.message) ||
						!strings.Contains(diagnostic, dir+"/todo/001-a.md") {
						t.Fatalf("%s %v: unexpected diagnostic %+v", dir, args, want)
					}
					if got := run(alias, args); got != want {
						t.Fatalf("%s %v: got %+v, want %+v", alias, args, got, want)
					}
				}
			}
			t.Chdir(root)
			compare("diagnostics", "./diagnostics/")
			t.Chdir(filepath.Join(root, "diagnostics"))
			compare(".", "./")
		}
	})

	for _, tc := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"valid", []string{good}, 0, "structure: valid", ""},
		{"valid json", []string{good, "--json"}, 0, `"valid":true`, ""},
		{"violation", []string{bad}, 1, "card-unplaced TASK-1", "structural violations"},
		{"violation json", []string{"--json", bad}, 1, `"card-unplaced"`, "structural violations"},
		{"broken file", []string{broken}, 2, "", "parse batch proposal"},
		{"missing file", []string{filepath.Join(root, "none.json")}, 2, "", "read batch proposal"},
		{"large file", []string{large}, 2, "", "larger than"},
		{"no file", nil, 2, "", "needs a proposal file"},
		{"two files", []string{good, bad}, 2, "", "one proposal file"},
		{"unknown flag", []string{good, "--fix"}, 2, "", "unknown flag"},
		{"help", []string{"--help"}, 0, "Usage:", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := runTask(append([]string{"batch-check"}, tc.args...), &out, &errOut)
			if code != tc.code {
				t.Fatalf("exit=%d want %d\nstdout=%s\nstderr=%s", code, tc.code, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), tc.stdout) || (tc.stdout == "" && out.Len() != 0) {
				t.Fatalf("stdout=%q", out.String())
			}
			if !strings.Contains(errOut.String(), tc.stderr) || (tc.stderr == "" && errOut.Len() != 0) {
				t.Fatalf("stderr=%q", errOut.String())
			}
		})
	}
	for _, args := range [][]string{{good}, {bad}, {good, "--json"}, {"--help"}} {
		var errOut bytes.Buffer
		if code := runTask(append([]string{"batch-check"}, args...), failingWriter{}, &errOut); code != 1 || !strings.Contains(errOut.String(), "sink closed") {
			t.Fatalf("args=%v exit=%d stderr=%s", args, code, errOut.String())
		}
	}
	for _, args := range [][]string{{good}, {good, "--json"}} {
		var errOut bytes.Buffer
		if code := runTask(append([]string{"batch-check"}, args...), shortOnlyWriter{}, &errOut); code != 1 || !strings.Contains(errOut.String(), "short write") {
			t.Fatalf("args=%v exit=%d stderr=%s", args, code, errOut.String())
		}
	}

	checkBoardError := func(want string) {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := runTask([]string{"batch-check", good}, &out, &errOut); code != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), want) {
			t.Fatalf("exit=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
		}
	}
	write("tasks/todo/002-b.md", "---\nid: TASK-2\ndepends-on: [\n---\n")
	checkBoardError("read frontmatter")
	if err := os.Remove("tasks/todo/002-b.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("todo", "tasks/alias.md"); err != nil {
		t.Fatal(err)
	}
	checkBoardError("symlink")
	if err := os.Remove("tasks/alias.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename("tasks", "board"); err != nil {
		t.Fatal(err)
	}
	checkBoardError("open tasks tree")
	if err := os.Symlink("board", "tasks"); err != nil {
		t.Fatal(err)
	}
	checkBoardError("open tasks tree")
	if err := os.Symlink(".", "team"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TASKS_DIR", "team/board")
	checkBoardError("without symlinks")
	t.Setenv("TASKS_DIR", "./team//board/")
	checkBoardError("without symlinks")
	t.Setenv("TASKS_DIR", "team/../board")
	checkBoardError("parent traversal")
}
