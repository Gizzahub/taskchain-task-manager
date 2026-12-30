package boardfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestResidueKeepsLegacyEngineStateEvenWhenReported(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy boardpolicy.Policy
		report bool
	}{
		{"legacy", boardpolicy.Default(), false},
		{"v4", residuePolicy(t), true},
		{"v5", v5Policy(t), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.policy.HasFileRole("AGENTS.md") {
				mustWrite(t, filepath.Join(dir, "AGENTS.md"), nil)
			}
			mustMkdir(t, filepath.Join(dir, "todo"))
			mustWrite(t, filepath.Join(dir, ".batch-state.yaml"), []byte("cursor: 1\n"))
			for _, name := range []string{".ce-metrics", ".ce-task-cleanup.lock", ".ce-task-cleanup-1234567890"} {
				mustMkdir(t, filepath.Join(dir, name))
				mustMkdir(t, filepath.Join(dir, name, "empty"))
				mustWrite(t, filepath.Join(dir, name, ".gitkeep"), nil)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { root.Close() })

			scan, err := ScanRoot(root, tc.policy)
			if err != nil {
				t.Fatal(err)
			}
			var reported, want []string
			for _, finding := range scan.Findings {
				reported = append(reported, finding.Path)
			}
			if tc.report {
				want = []string{".batch-state.yaml", ".ce-metrics", ".ce-task-cleanup-1234567890", ".ce-task-cleanup.lock"}
			}
			if !slices.Equal(reported, want) {
				t.Fatalf("reported %q, want %q", reported, want)
			}
			got, err := ResidueRoot(root, tc.policy)
			if err != nil {
				t.Fatal(err)
			}
			if got.Refuse != "" || len(got.Warnings) != 0 || len(got.Files) != 0 || !slices.Equal(got.Dirs, []string{"todo"}) {
				t.Fatalf("unexpected cleanup plan: %+v", got)
			}
		})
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

func TestLegacyEngineStateSnapshotSeverity(t *testing.T) {
	// An inferred state directory inherits the tracking status of its leaves.
	// The snapshot classifier reports the root once, never a cleanup target.
	for _, tc := range []struct {
		name    string
		source  SnapshotSource
		tracked bool
		want    SnapshotIssueSeverity
	}{
		{"local", SnapshotWorktree, false, SnapshotIssueResidue},
		{"tracked", SnapshotWorktree, true, SnapshotIssueError},
		{"index", SnapshotIndex, false, SnapshotIssueError},
		{"ref", SnapshotRef, false, SnapshotIssueError},
		{"non-git", SnapshotNonGit, false, SnapshotIssueError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{".batch-state.yaml", ".ce-metrics/count", ".ce-task-cleanup.lock/owner", ".ce-task-cleanup-1234567890/state"} {
				entries := []SnapshotEntry{{Path: path, Tracked: tc.tracked}}
				got := assessCardsOnly(t, tc.source, entries, v5Policy(t))
				root, _, _ := strings.Cut(path, "/")
				if len(got) != 1 || got[0].Path != root || got[0].Severity != tc.want ||
					!strings.Contains(got[0].Detail, "engine state") || got[0].Contract == "" || got[0].Action == "" {
					t.Fatalf("%s: want one engine-state finding for %s with severity %v, got %+v", path, root, tc.want, got)
				}
			}
		})
	}
}
