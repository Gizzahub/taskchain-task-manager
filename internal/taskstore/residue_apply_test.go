package taskstore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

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
