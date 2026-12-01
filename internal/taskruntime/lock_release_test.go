package taskruntime

import (
	"bytes"
	"os"
	"testing"
)

func TestLegacyUnlockKeepsReplacementLock(t *testing.T) {
	store := newStateStore(t.TempDir())
	unlock, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	original := store.lockPath()
	moved := original + ".own"
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("foreign-lock\n")
	if err := os.WriteFile(original, foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	unlock()
	got, err := os.ReadFile(original)
	if err != nil || !bytes.Equal(got, foreign) {
		t.Fatalf("replacement = %q err=%v", got, err)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("acquired lock missing after rename: %v", err)
	}
}
