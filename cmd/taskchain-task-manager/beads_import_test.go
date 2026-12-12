package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

func TestBeadsImportCreatesPrivateBoardAndRestoresSource(t *testing.T) {
	raw := []byte("{\"id\":\"a\",\"title\":\"First\",\"status\":\"closed\"}\n{\"id\":\"b\",\"title\":\"Next\",\"status\":\"open\",\"assignee\":\"alice\",\"dependencies\":[{\"issue_id\":\"b\",\"depends_on_id\":\"a\",\"type\":\"blocks\"}]}\n")
	bundle, err := convertBeads(raw)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "isolated")
	location, err := writeBeadsImport(dest, bundle)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := taskstore.ListReadOnly(filepath.Join(location, "tasks"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
	ready, err := taskstore.Ready(filepath.Join(location, "tasks"))
	if err != nil || len(ready) != 1 || ready[0].Card.ID != "TASK-2" {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	for _, name := range []string{"source.jsonl", "manifest.json", "tasks/todo/TASK-2.md", "tasks/done/TASK-1.md", "tasks/.task-manager-ids.json"} {
		info, err := os.Stat(filepath.Join(dest, name))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("permissions %s: %v %v", name, info, err)
		}
	}
	var out, diag bytes.Buffer
	if code := runBeadsRecoverSource([]string{"--dir", dest}, &out, &diag); code != 0 || !bytes.Equal(out.Bytes(), raw) {
		t.Fatalf("recover=%d %s", code, diag.String())
	}
	if _, err := writeBeadsImport(dest, bundle); err == nil {
		t.Fatal("overwrote existing destination")
	}
}
func TestBeadsImportFailureRetainsNoPublishedBoard(t *testing.T) {
	bundle, err := convertBeads([]byte("{\"id\":\"a\",\"title\":\"Task\",\"status\":\"open\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	bundle.Cards[0].Path = "bad/path"
	dest := filepath.Join(t.TempDir(), "isolated")
	_, err = writeBeadsImport(dest, bundle)
	if err == nil || !strings.Contains(err.Error(), "incomplete import retained") {
		t.Fatalf("error=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "tasks")); !os.IsNotExist(err) {
		t.Fatalf("published incomplete board: %v", err)
	}
	var out, diag bytes.Buffer
	if runBeadsRecoverSource([]string{"--dir", dest}, &out, &diag) != 1 || out.Len() != 0 {
		t.Fatalf("incomplete recovery: %s", diag.String())
	}
}
func TestBeadsImportRejectsTamperedSource(t *testing.T) {
	bundle, err := convertBeads([]byte("{\"id\":\"a\",\"title\":\"Task\",\"status\":\"open\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "isolated")
	if _, err := writeBeadsImport(dest, bundle); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "source.jsonl"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if runBeadsRecoverSource([]string{"--dir", dest}, &out, &diag) != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "SHA-256") {
		t.Fatalf("tampered recovery: %s", diag.String())
	}
}
func TestBeadsImportRefusesExistingBoardOrGitAncestor(t *testing.T) {
	for _, marker := range []string{".git", ".task-manager-ids.json"} {
		parent := t.TempDir()
		if err := os.WriteFile(filepath.Join(parent, marker), []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(parent, "new")
		if _, err := writeBeadsImport(dest, beadsConversionBundle{}); err == nil {
			t.Fatal("accepted existing repository or board")
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			t.Fatalf("wrote into existing ancestor: %v", err)
		}
	}
}
