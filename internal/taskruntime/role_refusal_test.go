package taskruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/testgit"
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

func TestRuntimeOwnerLookupIsIndependentOfHistoryScan(t *testing.T) {
	testgit.IsolateConfig(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("TASKS_DIR", "tasks")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	canonicalTestGit(t, root, "init", "-b", "main")
	ctx := context.Background()
	board := filepath.Join(root, "tasks")
	svc := NewService(root, NewExecutor())
	if _, err := svc.writerStore(ctx); err != nil {
		t.Fatalf("absent legacy board: %v", err)
	}
	if err := os.Mkdir(board, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.writerStore(ctx); err != nil {
		t.Fatalf("legacy board: %v", err)
	}
	if _, err := githistory.LocateBoard(ctx, board); err == nil {
		t.Fatal("history scan lost its independent environment guard")
	}
	loc, err := githistory.LocateBoardMetadata(ctx, board)
	if err != nil || loc == nil || loc.GitDirectory != filepath.Join(root, ".git") {
		t.Fatalf("location: %+v %v", loc, err)
	}
	state := filepath.Join(loc.GitDirectory, "taskchain-task-manager", "boards", loc.NamespaceKey)
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.writerStore(ctx); err == nil || !strings.Contains(err.Error(), "external role board") {
		t.Fatalf("partial external state admitted: %v", err)
	}
	if err := os.Remove(board); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.writerStore(ctx); err == nil {
		t.Fatal("missing board hid external state")
	}
	if err := os.Rename(state, state+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(state+".saved", state); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.writerStore(ctx); err == nil {
		t.Fatal("symlink state admitted")
	}
	t.Setenv("GIT_COMMON_DIR", root)
	if _, err := githistory.LocateBoardMetadata(ctx, board); err == nil {
		t.Fatal("redirected common directory admitted")
	}
}
