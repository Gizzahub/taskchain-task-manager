package boardruntime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanupAdoptionIsFalseWithoutABoard(t *testing.T) {
	_, adopted, err := cleanupAdoption(t.TempDir())
	if err != nil || adopted {
		t.Fatalf("adopted=%v err=%v", adopted, err)
	}
}

func TestCleanupStageNameStripsMarkdownSuffix(t *testing.T) {
	got, err := cleanupStageName("tasks/done/001-finished.md")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(got)
	if filepath.Dir(got) != "tasks/done" || strings.HasSuffix(base, ".md") {
		t.Fatalf("staging name = %s", got)
	}
	const prefix = ".ce-task-cleanup-"
	if !strings.HasPrefix(base, prefix) || len(base) < len(prefix)+16+1+len("001-finished") {
		t.Fatalf("staging name = %s", base)
	}
	hexPart := base[len(prefix) : len(prefix)+16]
	if base[len(prefix)+16] != '-' || !strings.HasSuffix(base, "-001-finished") {
		t.Fatalf("staging name = %s", base)
	}
	for _, c := range hexPart {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			t.Fatalf("nonce = %s", hexPart)
		}
	}
	again, err := cleanupStageName("tasks/done/001-finished.md.md")
	if err != nil || strings.HasSuffix(again, ".md") || !strings.HasSuffix(filepath.Base(again), "-001-finished") {
		t.Fatalf("repeated suffix = %s %v", again, err)
	}
}

func TestRemoveEmptyCleanupDirLeavesSymlinkAndNonDirectory(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "tasks", "done")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeEmptyCleanupDir(root, "tasks/done"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(empty); !os.IsNotExist(err) {
		t.Fatalf("empty directory err=%v", err)
	}
	file := filepath.Join(root, "tasks", "note")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeEmptyCleanupDir(root, "tasks/note"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(file); err != nil {
		t.Fatalf("file err=%v", err)
	}
	link := filepath.Join(root, "tasks", "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if err := removeEmptyCleanupDir(root, "tasks/link"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink info=%v err=%v", info, err)
	}
	kept := filepath.Join(root, "tasks", "full")
	if err := os.MkdirAll(filepath.Join(kept, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeEmptyCleanupDir(root, "tasks/full"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Fatalf("nonempty directory err=%v", err)
	}
	if err := removeEmptyCleanupDir(root, "tasks/absent"); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupWorktreeLock(t *testing.T) {
	for name, policy := range receiptPolicies(t) {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"tasks/done/001-done.md": doneCard("TASK-1")}
			if name != "legacy" {
				raw, err := policy.Canonical()
				if err != nil {
					t.Fatal(err)
				}
				files["tasks/.task-manager-policy.json"] = string(raw)
				files["tasks/.task-manager-transitions.json"] = fmt.Sprintf(
					`{"schemaVersion":2,"policyDigest":"%x","records":[]}`, sha256.Sum256(raw))
			}
			root := cleanupRepo(t, files)
			gitRun(t, root, "switch", "-q", "-c", "first")
			peer := filepath.Join(t.TempDir(), "peer")
			gitRun(t, root, "worktree", "add", "-q", "-b", "second", peer, "source")
			ctx := t.Context()
			oid, err := revParse(ctx, root, "source")
			if err != nil {
				t.Fatal(err)
			}
			expected := CleanupEntry{SourceOID: oid, Path: "tasks/done/001-done.md"}
			paths := func(dir string) (string, string) {
				t.Helper()
				raw, err := git(ctx, dir, "rev-parse", "--absolute-git-dir")
				if err != nil {
					t.Fatal(err)
				}
				external := filepath.Join(strings.TrimSpace(string(raw)), "ce", "task-cleanup", "apply.lock")
				local := filepath.Join(dir, ".ce-task-cleanup.lock")
				if name == "legacy" {
					return local, external
				}
				return external, local
			}
			first, otherFirst := paths(root)
			second, otherSecond := paths(peer)
			assertLock := func(path string, held bool) {
				t.Helper()
				info, err := os.Lstat(path)
				if held {
					if err != nil || !info.IsDir() {
						t.Fatalf("expected lock directory %s: %v", path, err)
					}
				} else if !os.IsNotExist(err) {
					t.Fatalf("unexpected lock at %s: %v", path, err)
				}
			}

			// The proof callback runs while the real cleanup lock is held.
			// Stop there so this checks contention without deleting any cards.
			stop := errors.New("stop at cleanup proof")
			err = applyCleanupGroup(ctx, root, "source", expected, func() ([]CleanupEntry, error) {
				assertLock(first, true)
				assertLock(otherFirst, false)
				err := applyCleanupGroup(ctx, root, "source", expected, func() ([]CleanupEntry, error) {
					t.Fatal("second cleanup entered the same worktree")
					return nil, stop
				})
				if !errors.Is(err, os.ErrExist) {
					t.Fatalf("same-worktree contention: %v", err)
				}
				err = applyCleanupGroup(ctx, peer, "source", expected, func() ([]CleanupEntry, error) {
					assertLock(first, true)
					assertLock(second, true)
					assertLock(otherSecond, false)
					return nil, stop
				})
				if !errors.Is(err, stop) {
					t.Fatalf("linked worktree could not enter cleanup: %v", err)
				}
				assertLock(first, true)
				assertLock(second, false)
				return nil, stop
			})
			if !errors.Is(err, stop) {
				t.Fatalf("first cleanup: %v", err)
			}
			for _, path := range []string{first, second, otherFirst, otherSecond} {
				assertLock(path, false)
			}
		})
	}
}
