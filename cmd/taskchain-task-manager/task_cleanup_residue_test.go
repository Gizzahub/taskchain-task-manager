package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func TestCleanupResidueRejectsSelectors(t *testing.T) {
	err := taskCleanup(context.Background(), []string{"--residue", "--all"}, ioDiscard())
	if err == nil || !strings.Contains(err.Error(), "choose --residue or explicit cards") {
		t.Fatalf("all: %v", err)
	}
	err = taskCleanup(context.Background(), []string{"--residue", "TASK-1"}, ioDiscard())
	if err == nil || !strings.Contains(err.Error(), "choose --residue or explicit cards") {
		t.Fatalf("card: %v", err)
	}
}

func TestCleanupResidueApplyRefusesUnadoptedBoard(t *testing.T) {
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	var out bytes.Buffer
	err = taskCleanup(context.Background(), []string{"--residue", "--apply"}, &out)
	if err == nil || !strings.Contains(err.Error(), "adopted file-role board") {
		t.Fatalf("apply: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || out.Len() != 0 {
		t.Fatalf("wrote entries=%v out=%q", entries, out.String())
	}
}

func TestCleanupResiduePreviewWritesNothing(t *testing.T) {
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	var out bytes.Buffer
	if err := taskCleanup(context.Background(), []string{"--residue"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No files changed") || !strings.Contains(out.String(), "0 residue path(s).") {
		t.Fatalf("preview = %q", out.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("preview wrote %v", entries)
	}
}

func ioDiscard() *bytes.Buffer { return &bytes.Buffer{} }

func TestCleanupResiduePartialFailure(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TASKS_DIR", "tasks")
	t.Chdir(root)
	gitFixture(t, root, "init", "-q")
	// Use the existing digest-bound format without activating a live board.
	policy, err := boardpolicy.NewV5(boardpolicy.Declaration{Modules: []string{}}, []boardpolicy.FileRoleV5{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := policy.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	for _, zone := range []string{"blocked", "todo"} {
		dir := filepath.Join("tasks", zone)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	journal := fmt.Sprintf(`{"schemaVersion":2,"policyDigest":"%x","records":[]}`, sha256.Sum256(raw))
	if err := os.WriteFile("tasks/.task-manager-policy.json", raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("tasks/.task-manager-transitions.json", []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}

	const keep = "tasks/blocked/.gitkeep"
	if err := os.Chmod("tasks/blocked", 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(filepath.Join(root, "tasks", "blocked"), 0o755); err != nil {
			t.Error(err)
		}
	})
	if err := os.Remove(keep); err == nil {
		t.Skip("filesystem permits removal from a read-only directory")
	} else if !os.IsPermission(err) {
		t.Fatal(err)
	}

	var out, diag bytes.Buffer
	code := runTask([]string{"cleanup", "--residue", "--apply", "--json"}, &out, &diag)
	if code != 1 || !strings.Contains(diag.String(), "removed todo/.gitkeep, todo; left blocked/.gitkeep: ") ||
		!strings.Contains(diag.String(), "permission denied") {
		t.Fatalf("exit %d stdout=%q stderr=%q", code, out.String(), diag.String())
	}
	var result struct {
		Apply     bool             `json:"apply"`
		Processed int              `json:"processed"`
		Paths     []string         `json:"paths"`
		Warnings  []residueWarning `json:"warnings"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Apply || result.Processed != 2 || !slices.Equal(result.Paths, []string{"tasks/todo/.gitkeep", "tasks/todo"}) ||
		!slices.Equal(result.Warnings, []residueWarning{{Path: "tasks/blocked", Cause: "directory is not empty"}}) {
		t.Fatalf("unexpected partial result: %+v", result)
	}
	if data, err := os.ReadFile(keep); err != nil || len(data) != 0 {
		t.Fatalf("failed target changed: %q, %v", data, err)
	}
	if _, err := os.Lstat("tasks/todo"); !os.IsNotExist(err) {
		t.Fatalf("later target remains: %v", err)
	}
}
