package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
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
