//go:build linux

package taskruntime

import (
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"os"
	"path/filepath"
	"testing"
)

func TestBoardLeaseScopeAndContention(t *testing.T) {
	common := t.TempDir()
	loc := githistory.BoardLocation{Repository: t.TempDir(), CommonDirectory: common, GitDirectory: common, NamespaceKey: "board", Board: "tasks"}
	var saved *BoardLease
	err := WithBoardLease(loc, "a", func(l *BoardLease) error {
		saved = l
		if err := l.Check(loc, "a", true); err != nil {
			t.Fatal(err)
		}
		other := loc
		other.Board = "different"
		if l.Check(other, "a", true) == nil || l.Check(loc, "b", true) == nil {
			t.Fatal("scope mismatch accepted")
		}
		if err := WithBoardLease(loc, "a", func(*BoardLease) error { t.Fatal("nested lease"); return nil }); err == nil {
			t.Fatal("reacquired")
		}
		store := newStateStore(common)
		if err := store.save([]Execution{{Task: "active"}}); err != nil {
			t.Fatal(err)
		}
		if l.Check(loc, "a", true) == nil {
			t.Fatal("active execution accepted")
		}
		return l.Check(loc, "a", false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Check(loc, "a", false) == nil {
		t.Fatal("expired lease reused")
	}
	if _, err := os.Lstat(newStateStore(common).lockPath()); !os.IsNotExist(err) {
		t.Fatal("lock retained")
	}
}

func TestBoardLeasePreservesReplacement(t *testing.T) {
	common := t.TempDir()
	loc := githistory.BoardLocation{CommonDirectory: common, NamespaceKey: "board"}
	path := newStateStore(common).lockPath()
	err := WithBoardLease(loc, "a", func(l *BoardLease) error {
		if err := os.Rename(path, filepath.Join(filepath.Dir(path), "original")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
		if l.Check(loc, "a", true) == nil {
			t.Fatal("replacement accepted")
		}
		return nil
	})
	if err == nil {
		t.Fatal("lost ownership unreported")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "replacement" {
		t.Fatalf("replacement lost: %v", err)
	}
}
