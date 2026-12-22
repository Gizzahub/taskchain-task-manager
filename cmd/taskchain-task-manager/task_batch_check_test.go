package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskBatchCheckExitCodes(t *testing.T) {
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
	if err := os.RemoveAll(filepath.Join(root, "tasks")); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runTask([]string{"batch-check", good}, &out, &errOut); code != 2 {
		t.Fatalf("missing board exit=%d want 2: %s", code, errOut.String())
	}
}
