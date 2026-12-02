package boardruntime

import (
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
