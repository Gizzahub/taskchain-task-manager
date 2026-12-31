package taskruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoleRefusalBeforeRuntimeMutation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TASKS_DIR", "custom")
	board := filepath.Join(root, "custom")
	if err := os.Mkdir(board, 0700); err != nil {
		t.Fatal(err)
	}
	svc := NewService(root, nil) // A refused board cannot invoke any provider.
	for name, version := range map[string]string{".task-manager-policy-activation.json": "4", ".task-manager-ids.json": "5", ".task-manager-transitions.json": "5"} {
		path := filepath.Join(board, name)
		if err := os.WriteFile(path, []byte("{\"schemaVersion\":"+version+"}"), 0600); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if _, err := svc.writerStore(ctx); err == nil || !strings.Contains(err.Error(), "runtime writer unavailable") {
			t.Fatalf("owner %s: %v", name, err)
		}
		run := func() error { t.Fatal("refused callback ran"); return nil }
		if err := svc.ProtectCleanup(ctx, nil, run); err == nil {
			t.Fatal("cleanup ran")
		}
		if err := svc.ProtectLock(ctx, run); err == nil {
			t.Fatal("maintenance ran")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
