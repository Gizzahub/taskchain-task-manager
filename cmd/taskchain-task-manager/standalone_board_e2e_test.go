package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/outputvocab"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

func TestLocalBoardRunsWithOnlyTheProductBinary(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binDir := buildFixtureCLI(t, repoRoot, t.TempDir())
	t.Setenv("PATH", binDir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	cwd := t.TempDir()
	board := filepath.Join(cwd, "tasks")
	runBoard := func(command string, result any, args ...string) {
		t.Helper()
		argv := append([]string{command, "--dir", board, "--json"}, args...)
		code, stdout, stderr := runWorkspaceBundleCLI(t, cwd, argv...)
		if code != 0 || len(stderr) != 0 {
			t.Fatalf("%s: exit=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
		if err := json.Unmarshal(stdout, result); err != nil {
			t.Fatalf("%s: decode result: %v", command, err)
		}
	}
	var initialized struct {
		Directory string `json:"directory"`
	}
	runBoard("init", &initialized)
	if initialized.Directory != board {
		t.Fatalf("init directory = %q, want %q", initialized.Directory, board)
	}

	var first, second taskstore.Entry
	runBoard("create", &first, "--title", "First task")
	runBoard("create", &second, "--title", "Second task", "--depends-on", first.Card.ID)
	if first.Card.ID != "TASK-1" || second.Card.ID != "TASK-2" {
		t.Fatalf("created IDs = %q, %q, want TASK-1 and TASK-2", first.Card.ID, second.Card.ID)
	}
	var ready entryList
	runBoard("ready", &ready)
	if len(ready.Entries) != 1 || ready.Entries[0].Card.ID != first.Card.ID {
		t.Fatalf("ready = %+v, want only TASK-1", ready.Entries)
	}

	claimArgs := []string{"--id", first.Card.ID, "--owner", "fixture", "--token", "0123456789abcdef0123456789abcdef"}
	var claim taskstore.ClaimRecord
	runBoard("claim", &claim, claimArgs...)
	if claim.Status != outputvocab.ClaimHeld {
		t.Fatalf("claim status = %q, want held", claim.Status)
	}
	var moved taskstore.TransitionResult
	runBoard("transition", &moved, append(claimArgs, "--request-id", "11111111111111111111111111111111", "--from", "todo", "--to", "doing")...)
	if moved.ID != first.Card.ID || moved.From != "todo" || moved.To != "doing" || moved.Status != outputvocab.Completed {
		t.Fatalf("transition = %+v, want TASK-1 todo -> doing", moved)
	}
	if _, err := os.Stat(filepath.Join(board, moved.Path)); err != nil {
		t.Fatalf("moved card: %v", err)
	}
	runBoard("release", &claim, claimArgs...)
	if claim.Status != outputvocab.ClaimReleased {
		t.Fatalf("release status = %q, want released", claim.Status)
	}
}
