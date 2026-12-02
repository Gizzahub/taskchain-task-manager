package boardfiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func TestResidueSelectsFlaggedGitkeepAndEmptyDirectories(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "todo"))
	mustMkdir(t, filepath.Join(dir, "review"))
	mustMkdir(t, filepath.Join(dir, "doing"))
	mustMkdir(t, filepath.Join(dir, "blocked"))
	mustMkdir(t, filepath.Join(dir, ".ce"))
	mustWrite(t, filepath.Join(dir, "todo", ".gitkeep"), nil)
	mustWrite(t, filepath.Join(dir, "review", ".gitkeep"), []byte("x"))
	mustWrite(t, filepath.Join(dir, "doing", "note.txt"), []byte("stay"))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	got, err := ResidueRoot(root, residuePolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Refuse != "" {
		t.Fatalf("result = %+v", got)
	}
	if len(got.Files) != 1 || got.Files[0] != "todo/.gitkeep" {
		t.Fatalf("files = %#v", got.Files)
	}
	if len(got.Dirs) != 2 || got.Dirs[0] != "blocked" || got.Dirs[1] != "todo" {
		t.Fatalf("dirs = %#v", got.Dirs)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".ce")); err != nil {
		t.Fatal(err)
	}
}

func TestResidueDisabledPolicyKeepsGitkeepAndListsEmptyDirectories(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "todo"))
	mustWrite(t, filepath.Join(dir, "todo", ".gitkeep"), nil)
	mustMkdir(t, filepath.Join(dir, "blocked"))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	got, err := ResidueRoot(root, boardpolicy.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || len(got.Files) != 0 || len(got.Dirs) != 1 || got.Dirs[0] != "blocked" {
		t.Fatalf("result = %+v", got)
	}
}

func TestResidueDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	mustMkdir(t, filepath.Join(outside, "hidden"))
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	got, err := ResidueRoot(root, residuePolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Refuse != "" || len(got.Files) != 0 || len(got.Dirs) != 0 || len(got.Warnings) != 1 || got.Warnings[0].Path != "link" {
		t.Fatalf("result = %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(outside, "hidden")); err != nil {
		t.Fatal(err)
	}
}

func TestResidueRefusesSymlinkBoardRoot(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "tasks")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	got, err := Residue(filepath.Dir(link), "tasks", residuePolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Refuse == "" || len(got.Files) != 0 || len(got.Dirs) != 0 {
		t.Fatalf("result = %+v", got)
	}
}

func residuePolicy(t *testing.T) boardpolicy.Policy {
	t.Helper()
	policy, err := boardpolicy.Parse([]byte("schema-version: 4\nboard-policy:\n  modules: []\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: [AGENTS.md]\n    templates: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResidueMissingBoardIsEmpty(t *testing.T) {
	got, err := Residue(t.TempDir(), "tasks", boardpolicy.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.Refuse != "" || len(got.Files) != 0 || len(got.Dirs) != 0 {
		t.Fatalf("result = %+v", got)
	}
}
