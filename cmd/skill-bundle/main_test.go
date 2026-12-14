package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) (string, bundle, bundle) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "skills")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	old := bundle{"task-manager-a": {"SKILL.md": "old"}, "task-manager-b": {"SKILL.md": "old"}}
	next := bundle{"task-manager-a": {"SKILL.md": "new", "references/run.md": "ref"}, "task-manager-b": {"SKILL.md": "new"}}
	if err := deploy(root, nil, old, true); err != nil {
		t.Fatal(err)
	}
	return root, old, next
}

func assertInstalled(t *testing.T, root string, b bundle) {
	t.Helper()
	for name, f := range b {
		if err := check(filepath.Join(root, name), f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreviewApplyRepeatRollback(t *testing.T) {
	root, old, next := fixture(t)
	if err := deploy(root, old, next, false); err != nil {
		t.Fatal(err)
	}
	assertInstalled(t, root, old)
	if err := deploy(root, old, next, true); err != nil {
		t.Fatal(err)
	}
	assertInstalled(t, root, next)
	if err := deployWithRename(root, old, next, true, func(string, string) error { t.Fatal("unexpected write"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := deploy(root, next, old, true); err != nil {
		t.Fatal(err)
	}
	assertInstalled(t, root, old)
}

func TestRefuseDriftBeforeAnyMove(t *testing.T) {
	for _, name := range []string{"SKILL.md", ".local"} {
		t.Run(name, func(t *testing.T) {
			root, old, next := fixture(t)
			file := filepath.Join(root, "task-manager-b", name)
			if err := os.WriteFile(file, []byte("mine"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := deploy(root, old, next, true); err == nil {
				t.Fatal("accepted local changes")
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "mine" {
				t.Fatal("lost user data")
			}
			if err := check(filepath.Join(root, "task-manager-a"), old["task-manager-a"]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInterruptedSwap(t *testing.T) {
	root, old, next := fixture(t)
	calls := 0
	stop := errors.New("swap failed")
	err := deployWithRename(root, old, next, true, func(src, dst string) error {
		calls++
		if calls == 4 {
			return stop
		}
		return os.Rename(src, dst)
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	assertInstalled(t, root, old)
}

func TestRefuseLockAndDanglingLink(t *testing.T) {
	root, old, next := fixture(t)
	if err := os.Mkdir(filepath.Join(filepath.Dir(root), ".task-manager-skills.lock"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := deploy(root, old, next, true); err == nil {
		t.Fatal("ignored existing lock")
	}
	assertInstalled(t, root, old)
	if err := os.Symlink("absent", filepath.Join(root, "task-manager-a", "local")); err != nil {
		t.Skip(err)
	}
	if _, err := plan(root, old, next); err == nil {
		t.Fatal("accepted link")
	}
}

func TestMissingReference(t *testing.T) {
	b := bundle{"task-manager-a": {"SKILL.md": "---\nname: task-manager-a\n---\n[guide](references/guide.md)"}}
	if validate(b) == nil {
		t.Fatal("accepted missing guide")
	}
}
