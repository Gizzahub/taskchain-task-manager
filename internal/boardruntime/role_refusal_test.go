package boardruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReconcileGuardsExplicitBoardBeforeRuntimeLock(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TASKS_DIR", "tasks")
	board := filepath.Join(root, "custom")
	if err := os.Mkdir(board, 0700); err != nil {
		t.Fatal(err)
	}
	owner := filepath.Join(board, ".task-manager-policy-activation.json")
	if err := os.WriteFile(owner, []byte(`{"schemaVersion":4}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Reconcile(context.Background(), root, "custom", false)
	if err == nil || !strings.Contains(err.Error(), "runtime writer unavailable") || result.Applied {
		t.Fatalf("explicit board escaped refusal: %+v %v", result, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected runtime state: %v %v", entries, err)
	}
}
