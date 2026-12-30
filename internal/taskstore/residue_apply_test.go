package taskstore

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func TestResiduePreservesWriterAfterScan(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "todo"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	policy := residueApplyPolicy(t)
	plan, err := boardfiles.ResidueRoot(root, policy)
	if err != nil || plan.Refuse != "" || len(plan.Dirs) != 1 || plan.Dirs[0] != "todo" {
		t.Fatalf("expected empty todo in plan: %+v, %v", plan, err)
	}

	// Place the competing write exactly between discovery and removal.
	card := filepath.Join(dir, "todo", "1-new.md")
	const content = "# New card\n"
	written := make(chan error, 1)
	go func() { written <- os.WriteFile(card, []byte(content), 0o644) }()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	var out ResidueOutcome
	failures := removeResiduePaths(root, plan.Files, plan.Dirs, &out)
	if len(failures) != 0 || len(out.Removed) != 0 || len(out.Warnings) != 1 ||
		out.Warnings[0].Path != "todo" || out.Warnings[0].Cause != "directory is not empty" {
		t.Fatalf("expected a nonempty directory warning: %+v, failures %v", out, failures)
	}
	if warnings := pruneEmptyParents(root, "todo", policy); len(warnings) != 0 {
		t.Fatalf("writer pruning should stop quietly: %v", warnings)
	}
	if data, err := os.ReadFile(card); err != nil || string(data) != content {
		t.Fatalf("competing write changed: %q, %v", data, err)
	}
}

func TestRemoveResidueReportsPartialFailureAndContinues(t *testing.T) {
	dir := t.TempDir()
	for _, zone := range []string{"blocked", "todo"} {
		if err := os.Mkdir(filepath.Join(dir, zone), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, zone, ".gitkeep"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Probe the actual filesystem. Privileged users can unlink even in a read-only directory.
	blocked := filepath.Join(dir, "blocked")
	keep := filepath.Join(blocked, ".gitkeep")
	if err := os.Chmod(blocked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(blocked, 0o755); err != nil {
			t.Error(err)
		}
	})
	if err := os.Remove(keep); err == nil {
		t.Skip("filesystem permits removal from a read-only directory")
	} else if !os.IsPermission(err) {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	out, err := removeResidue(root, residueApplyPolicy(t))
	if err == nil || !strings.Contains(err.Error(), "removed todo/.gitkeep, todo; left blocked/.gitkeep:") {
		t.Fatalf("missing partial cleanup diagnostic: %v", err)
	}
	if !slices.Equal(out.Removed, []string{"todo/.gitkeep", "todo"}) ||
		len(out.Warnings) != 1 || out.Warnings[0].Path != "blocked" || out.Warnings[0].Cause != "directory is not empty" {
		t.Fatalf("unexpected partial cleanup: %+v", out)
	}
	if data, err := os.ReadFile(keep); err != nil || len(data) != 0 {
		t.Fatalf("failed target changed: %q, %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "todo")); !os.IsNotExist(err) {
		t.Fatalf("later target remains: %v", err)
	}
}

func TestRemoveResidueDeletesGitkeepThenEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "todo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".ce"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".ce-task-cleanup.lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	quarantine, err := os.MkdirTemp(dir, ".ce-task-cleanup-")
	if err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(quarantine, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(quarantine, ".gitkeep")
	if err := os.WriteFile(keep, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "todo", ".gitkeep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "review.gitkeep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	outcome, err := removeResidue(root, residueApplyPolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.Removed) != 2 || outcome.Removed[0] != "todo/.gitkeep" || outcome.Removed[1] != "todo" {
		t.Fatalf("removed = %#v warnings = %#v", outcome.Removed, outcome.Warnings)
	}
	if _, err := os.Lstat(filepath.Join(dir, "todo")); !os.IsNotExist(err) {
		t.Fatalf("todo remains: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ce")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ce-task-cleanup.lock")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(empty); err != nil || !info.IsDir() {
		t.Fatalf("quarantine directory changed: %v, %v", info, err)
	}
	if info, err := os.Lstat(keep); err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		t.Fatalf("quarantine file changed: %v, %v", info, err)
	}
}

func TestWriterPruningKeepsEmptyQuarantine(t *testing.T) {
	dir := t.TempDir()
	quarantine, err := os.MkdirTemp(dir, ".ce-task-cleanup-")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if warnings := pruneEmptyParents(root, filepath.Base(quarantine), residueApplyPolicy(t)); len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if info, err := os.Lstat(quarantine); err != nil || !info.IsDir() {
		t.Fatalf("empty quarantine changed: %v, %v", info, err)
	}
}

func TestRemoveResidueRefusesDisabledPolicyWithoutDeleting(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "blocked"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	if _, err := removeResidue(root, boardpolicy.Default()); err == nil {
		t.Fatal("disabled policy was accepted")
	}
	if _, err := os.Lstat(filepath.Join(dir, "blocked")); err != nil {
		t.Fatal(err)
	}
}

func TestApplyResidueDoesNotLockAnUnadoptedBoard(t *testing.T) {
	dir := t.TempDir()
	if _, err := ApplyResidue(dir); err == nil {
		t.Fatal("unadopted board was accepted")
	}
	if _, err := os.Lstat(filepath.Join(dir, ".task-manager.lock")); !os.IsNotExist(err) {
		t.Fatalf("board lock = %v", err)
	}
}

func TestPruneEmptyParentsStopsAtRootAndKeepsEngineDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "todo", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".ce"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	warnings := pruneEmptyParents(root, "todo/nested", residueApplyPolicy(t))
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if _, err := os.Lstat(filepath.Join(dir, "todo")); !os.IsNotExist(err) {
		t.Fatalf("todo remains: %v", err)
	}
	if _, err := root.Lstat("."); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ce")); err != nil {
		t.Fatal(err)
	}
}

func residueApplyPolicy(t *testing.T) boardpolicy.Policy {
	t.Helper()
	policy, err := boardpolicy.Parse([]byte("schema-version: 4\nboard-policy:\n  modules: []\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: [AGENTS.md]\n    templates: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	return policy
}
