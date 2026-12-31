package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/testgit"
)

// initGitRepo turns the test's working directory into a COMMITTED repository.
// The reservation ledger lives in the git common dir, and the ported
// allocator also scans git history, whose scan aborts over a repository with
// no commits rather than folding to zero — so the seed commit is part of the
// fixture, not decoration.
func initGitRepo(t *testing.T) {
	t.Helper()
	testgit.IsolateConfig(t)
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "test"},
		{"add", "-A"},
		{"commit", "-qm", "board", "--allow-empty"},
	} {
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func writeCardFile(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(".", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTaskNewReservesThroughLedgerFloor is the id-reservation bundle's ledger
// boundary, re-driven through the converged `task new` wiring: the ledger
// floor beats the tree scan, and a body-quoted id in a fence is prose that
// raises neither. The card's full byte shape is covered by the scaffold test
// in internal/taskflow, so this boundary only tracks where the number came
// from.
func TestTaskNewReservesThroughLedgerFloor(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	initGitRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".git", "ce", "card-id-reservations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "ce", "card-id-reservations", "highest.json"), []byte("{\"TASK\": 5}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeCardFile(t, "tasks/todo/001-real.md", "---\nid: TASK-001\ntitle: real\ntype: chore\npriority: P3\nstatus: todo\ncreated: 2026-09-29\n---\n\n## Summary\n\nbody quoting an old probe card:\n\n```bash\nid: TASK-999\n```\n")

	var out, diag bytes.Buffer
	code := runTask([]string{"new", "task", "--title", "Floor probe",
		"--criterion", "bound | verify: `test -f absent-floor-probe-marker.txt`"}, &out, &diag)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, diag.String())
	}
	if got := out.String(); got != "✅ Created tasks/todo/006-floor-probe.md (TASK-006)\n" {
		t.Fatalf("stdout=%q", got)
	}
	ledger, err := os.ReadFile(filepath.Join(dir, ".git", "ce", "card-id-reservations", "highest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(ledger) != "{\n  \"TASK\": 6\n}\n" {
		t.Fatalf("ledger=%q", string(ledger))
	}
}

// TestTaskNewRefusesFullNumberSpace is the id-reservation bundle's ceiling
// boundary through the converged wiring: a tree at the three-digit ceiling
// refuses creation, and the refusal reserves nothing.
func TestTaskNewRefusesFullNumberSpace(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	initGitRepo(t)
	writeCardFile(t, "tasks/todo/999-ceiling.md", "---\nid: TASK-999\ntitle: ceiling\ntype: chore\npriority: P3\nstatus: todo\ncreated: 2026-09-29\n---\n\n## Summary\n\ntop of the number space\n")

	var out, diag bytes.Buffer
	code := runTask([]string{"new", "task", "--title", "Over the top"}, &out, &diag)
	if code != 1 || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q", code, out.String())
	}
	if got := diag.String(); got != "Error: the dialect number space is full\n" {
		t.Fatalf("stderr=%q", got)
	}
	// A refusal must not leave a ledger behind: the number was not reserved.
	if _, err := os.Stat(filepath.Join(dir, ".git", "ce", "card-id-reservations", "highest.json")); !os.IsNotExist(err) {
		t.Fatalf("ledger exists after refusal: %v", err)
	}
}

// TestTaskNewFloorIgnoresBodyQuotedIDWithoutLedger is the id-reservation
// bundle's no-ledger boundary: with the ledger absent, the tree scan alone
// numbers the board, and it counts frontmatter ids only.
func TestTaskNewFloorIgnoresBodyQuotedIDWithoutLedger(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	initGitRepo(t)
	writeCardFile(t, "tasks/todo/001-real.md", "---\nid: TASK-001\n---\n\n```bash\nid: TASK-999\n```\n")

	var out, diag bytes.Buffer
	if code := runTask([]string{"new", "task", "--title", "Second"}, &out, &diag); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, diag.String())
	}
	// Frontmatter 1, ledger absent: the next number is 2. Counting the quoted
	// 999 would have spelled 1000, which is no card number at all. With no
	// criterion given the template's placeholder is all the validator sees, so
	// the post-write verdict carries its warning between the Created line and
	// the placeholder hint — the reference's own new-then-validate order.
	want := "✅ Created tasks/todo/002-second.md (TASK-002)\n" +
		"   ⚠️  criterion_placeholder: criterion is an unfilled <...> placeholder: <observable condition>\n" +
		"   next: replace the placeholder criterion with real ones, each bound with `| verify:`\n"
	if got := out.String(); got != want {
		t.Fatalf("stdout=%q", got)
	}
}

// TestTaskNewUsageAndInputRefusals pins the exit-code boundary of the
// converged `task new`: every refusal caused by what the caller typed exits 2
// with an empty stdout, whatever engine refuses it.
func TestTaskNewUsageAndInputRefusals(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	initGitRepo(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"new", "task", "--bogus"}, "unknown argument --bogus"},
		{"kind required", []string{"new"}, "kind is required"},
		{"zone positional", []string{"new", "todo", "--title", "x"}, "is a zone name, not a kind"},
		{"unknown kind", []string{"new", "story", "--title", "x"}, "unknown kind"},
		{"title required", []string{"new", "task"}, "--title is required"},
		{"unbound criterion", []string{"new", "task", "--title", "x", "--criterion", "no binding"}, "needs a backtick command"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			if code := runTask(tc.args, &out, &diag); code != 2 || out.Len() != 0 {
				t.Fatalf("code=%d stdout=%q", code, out.String())
			}
			if !strings.Contains(diag.String(), tc.want) {
				t.Fatalf("stderr=%q want substring %q", diag.String(), tc.want)
			}
		})
	}
}

func TestIntakeRefusesNonWorkBeforeReservation(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	initGitRepo(t)
	for _, tc := range []struct {
		kind, action, destination string
	}{
		{"task", "monitor", "monitor owner"},
		{"issue", "drill", "runbook"},
		{"plan", "human", "responsible person"},
		{"task", "verification", "checklist"},
		{"backlog", "decision", "decision owner"},
		{"task", "wait", "original request"},
	} {
		code, out, diag := runTaskOut(t, "new", tc.kind, "--title", "Follow up", "--next-action", tc.action, "--origin-key", "service/status", "--json")
		if code != 2 || out != "" || !strings.Contains(diag, tc.destination) {
			t.Fatalf("%s: %d %q %q", tc.action, code, out, diag)
		}
	}
	for _, flags := range [][]string{
		{}, {""}, {"unknown"}, {"--json"}, {"work", "--next-action", "wait"},
		{"wait", "--next-action", "work"}, {"work", "--agent", " Human "},
		{"work", "--exec-tier", "human"},
	} {
		args := append([]string{"new", "task", "--title", "Example", "--next-action"}, flags...)
		if code, out, diag := runTaskOut(t, args...); code != 2 || out != "" || !strings.Contains(diag, "--next-action") {
			t.Fatalf("%q: %d %q %q", flags, code, out, diag)
		}
	}
	for _, path := range []string{"tasks", ".git/ce/card-id-reservations"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("refusal touched %s: %v", path, err)
		}
	}
}

func TestIntakeRefusesWaitEvenOnExistingWork(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	if err := os.Mkdir("tasks", 0755); err != nil {
		t.Fatal(err)
	}
	args := []string{"new", "task", "--title", "Build monitor", "--origin-key", "alarm/ui", "--criterion", "Check output | verify: human — operator"}
	if code, _, diag := runTaskOut(t, append(args, "--next-action", "work")...); code != 0 {
		t.Fatal(code, diag)
	}
	path := "tasks/todo/001-build-monitor.md"
	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte("next-action")) {
		t.Fatal(err, string(before))
	}
	if code, out, diag := runTaskOut(t, append(args, "--next-action", "wait")...); code != 2 || out != "" || !strings.Contains(diag, "original request") {
		t.Fatal(code, out, diag)
	}
	if code, out, diag := runTaskOut(t, args...); code != 0 || !strings.Contains(out, "Exists") {
		t.Fatal(code, out, diag)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal(err, string(after))
	}
}

func TestIntakeRefusesWritesOnHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	initGitRepo(t)
	for _, args := range [][]string{
		{"new", "--help"},
		{"new", "task", "--title", "Example", "--help", "--next-action", "wait"},
		{"new", "issue", "--title", "Example", "--next-action", "work", "--json", "-h"},
		{"new", "task", "--title", "Example", "--id", "TASK-001", "-h"},
	} {
		code, out, diag := runTaskOut(t, args...)
		if code != 0 || diag != "" || !strings.HasPrefix(out, "usage:") || !strings.Contains(out, "--next-action") || strings.Contains(out, "Created") {
			t.Fatalf("%q: %d %q %q", args, code, out, diag)
		}
	}
	if code, out, diag := runTaskOut(t, "new", "task", "--bogus"); code != 2 || out != "" || !strings.Contains(diag, "--next-action") {
		t.Fatalf("unknown flag: %d %q %q", code, out, diag)
	}
	for _, path := range []string{"tasks", ".git/ce/card-id-reservations"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("help touched %s: %v", path, err)
		}
	}
}
