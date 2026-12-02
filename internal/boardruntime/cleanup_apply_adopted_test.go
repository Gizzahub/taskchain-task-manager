package boardruntime

import (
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
