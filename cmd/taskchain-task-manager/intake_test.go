package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func intakeRun(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, diag bytes.Buffer
	got := runTask(args, &out, &diag)
	if got != want || (want != 0 && (out.Len() != 0 || diag.Len() == 0)) || (want == 0 && diag.Len() != 0) {
		t.Fatalf("%v exit %d stdout=%q stderr=%q", args, got, out.String(), diag.String())
	}
	return out.String()
}

func TestParseIntakeOrigin(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	if err := os.Mkdir("tasks", 0755); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t)
	lookup := []string{"list", "--origin-key", "true", "--json"}
	if got := intakeRun(t, 0, lookup...); got != "[]\n" {
		t.Fatal(got)
	}
	create := []string{"new", "task", "--title", "Check intake", "--criterion", "bound | verify: `test -f probe.txt`", "--origin-key", "true", "--json"}
	if got := intakeRun(t, 0, create...); !strings.Contains(got, `"existing": false`) {
		t.Fatal(got)
	}
	path := "tasks/todo/001-check-intake.md"
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	original := read(path)
	if !strings.Contains(original, "origin-key: \"true\"\n") {
		t.Fatal(original)
	}
	ledger := ".git/ce/card-id-reservations/highest.json"
	before := read(ledger)
	if got := intakeRun(t, 0, create...); !strings.Contains(got, `"existing": true`) {
		t.Fatal(got)
	}
	if read(path) != original {
		t.Fatal("rewrote existing card")
	}
	if err := os.Mkdir("tasks/_archive", 0755); err != nil {
		t.Fatal(err)
	}
	archived := "tasks/_archive/001-check-intake.md"
	if err := os.Rename(path, archived); err != nil {
		t.Fatal(err)
	}
	if got := intakeRun(t, 0, create...); !strings.Contains(got, archived) {
		t.Fatal(got)
	}
	intakeRun(t, 2, "new", "issue", "--title", "Issue", "--origin-key", "true")
	writeCardFile(t, "tasks/archive/002-another.md", strings.Replace(original, "TASK-001", "TASK-002", 1))
	var matches []map[string]string
	got := intakeRun(t, 0, lookup...)
	if json.Unmarshal([]byte(got), &matches) != nil || len(matches) != 2 || matches[0]["path"] != archived || matches[1]["id"] != "TASK-002" {
		t.Fatal(got)
	}
	intakeRun(t, 2, create...)
	if read(ledger) != before || read(archived) != original {
		t.Fatal("lookup, replay or conflict changed board")
	}
}

func TestParseIntakeFailures(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	writeCardFile(t, "tasks/todo/001-a.md", "---\nid: TASK-001\norigin-key: \"Case/key\"\n---\n")
	if got := intakeRun(t, 0, "list", "--origin-key", "case/key", "--json"); got != "[]\n" {
		t.Fatal(got)
	}
	for _, key := range []string{"", "-foo", "ab c", strings.Repeat("x", 201)} {
		intakeRun(t, 2, "new", "task", "--title", "bad", "--origin-key", key)
	}
	intakeRun(t, 2, "new", "task", "--title", "bad", "--origin-key", "a", "--origin-key", "b")
	writeCardFile(t, "tasks/todo/002-b.md", "---\nid: TASK-002\norigin-key: [broken\n---\n")
	intakeRun(t, 2, "new", "task", "--title", "bad", "--origin-key", "broken")
	if err := os.Symlink("missing", "tasks/todo/000-broken.md"); err != nil {
		t.Fatal(err)
	}
	intakeRun(t, 1, "list", "--origin-key", "Case/key", "--json")
	intakeRun(t, 1, "new", "task", "--title", "bad", "--origin-key", "another")
}

func TestParseIntakeReportRoute(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "/ignored")
	if got := intakeRun(t, 0, "report-route", "--json"); got != "{\"status\":\"undeclared\",\"route\":null,\"tracker\":null,\"externalWrite\":null,\"writer\":null}\n" {
		t.Fatal(got)
	}
	intakeRun(t, 0, "report-route", "-h")
	intakeRun(t, 2, "report-route", "--json", "--help")
	write := func(s string) { writeCardFile(t, "ce-tasks.yaml", s) }
	write("other: true\n")
	if !strings.HasPrefix(intakeRun(t, 0, "report-route"), "UNDECLARED") {
		t.Fatal("missing block")
	}
	for _, tc := range []struct{ route, extra, want string }{
		{"board", "", "writer: taskchain-task-manager task new issue"},
		{"none", "", "next: report"},
		{"github", "  tracker: https://example.org/org/project\n", "external-write: confirm"},
		{"gitlab", "  tracker: https://example.org:8443/group/org/project\n", "external-write: confirm"},
	} {
		write("issue-reporting:\n  schema-version: 1\n  route: " + tc.route + "\n" + tc.extra)
		if got := intakeRun(t, 0, "report-route"); !strings.Contains(got, tc.want) {
			t.Fatal(got)
		}
		var data map[string]any
		got := intakeRun(t, 0, "report-route", "--json")
		if json.Unmarshal([]byte(got), &data) != nil || len(data) != 5 || data["route"] != tc.route || data["status"] != "declared" {
			t.Fatal(got)
		}
	}
	for _, raw := range []string{"[", "null", "{schema-version: '1', route: board}", "{schema-version: 1, route: github}", "{schema-version: 1, route: board, tracker: null}", "{schema-version: 1, route: none, external-write: confirm}", "{schema-version: 1, route: unknown}"} {
		write("issue-reporting: " + raw)
		intakeRun(t, 1, "report-route", "--json")
	}
	for _, url := range []string{"http://example.org/a/b", "https://u@example.org/a/b", "https://example.org/a/b.git", "https://example.org/a/b/", "https://example.org/a/%2e%2e", "https://example.org/a/b?x", "https://example.org/a/b#", "https://example.org/a/b/c"} {
		write("issue-reporting:\n  schema-version: 1\n  route: github\n  tracker: '" + url + "'\n")
		intakeRun(t, 1, "report-route", "--json")
	}
}

func TestParseIntakeValidateOrigin(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	initGitRepo(t)
	const path = "tasks/todo/001-example.md"
	writeCardFile(t, path, "---\nid: TASK-001\ntitle: Example\ntype: chore\norigin-key: true\n---\n")
	var out, diag bytes.Buffer
	if code := runTask([]string{"validate", path}, &out, &diag); code != 1 || !strings.Contains(out.String()+diag.String(), "origin-key") {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), diag.String())
	}
}

func TestParseIntakeReusesLiveBoardVerdict(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	initGitRepo(t)
	const path = "tasks/todo/001-child.md"
	const child = "---\nid: TASK-001\nparent: PLAN-001\norigin-key: \"group/child\"\ntitle: Child\ntype: chore\npriority: P3\ncreated: 2026-12-01\n---\n"
	writeCardFile(t, path, child)
	writeCardFile(t, "tasks/plan/001-parent.md", "---\nid: PLAN-001\ntitle: Parent\ntype: plan\nchildren: []\n---\n")
	got := intakeRun(t, 0, "new", "task", "--title", "Child", "--origin-key", "group/child", "--json")
	var result struct {
		Existing, Valid bool
		Errors          []string
	}
	if json.Unmarshal([]byte(got), &result) != nil || !result.Existing || result.Valid || !strings.Contains(strings.Join(result.Errors, "\n"), "parent: Declared parent") {
		t.Fatal(got)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != child {
		t.Fatalf("changed child %q: %v", raw, err)
	}
	if _, err := os.Stat(".git/ce/card-id-reservations/highest.json"); !os.IsNotExist(err) {
		t.Fatalf("unexpected reservation: %v", err)
	}
}
