package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func verifiedImportFixture(t *testing.T) string {
	t.Helper()
	raw := []byte("{\"id\":\"a\",\"title\":\"First\",\"status\":\"closed\"}\n{\"id\":\"b\",\"title\":\"Next\",\"status\":\"open\",\"owner\":\"synthetic\",\"dependencies\":[{\"issue_id\":\"b\",\"depends_on_id\":\"a\",\"type\":\"blocks\"}]}\n")
	bundle, err := convertBeads(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "isolated")
	if _, err := writeBeadsImport(dir, bundle); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestBeadsVerifyImportPassesWithoutWriting(t *testing.T) {
	dir := verifiedImportFixture(t)
	before, err := os.ReadFile(filepath.Join(dir, "tasks/.task-manager-ids.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if code := runBeadsVerifyImport([]string{"--dir", dir, "--json"}, &out, &diag); code != 0 {
		t.Fatalf("code=%d error=%s", code, diag.String())
	}
	var result beadsVerifyResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Cards != 2 || result.Authenticated || result.CutoverAuthorized {
		t.Fatalf("unexpected result: %+v", result)
	}
	after, err := os.ReadFile(filepath.Join(dir, "tasks/.task-manager-ids.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ledger changed: %v", err)
	}
}
func TestBeadsVerifyImportRejectsChangedParts(t *testing.T) {
	for _, tc := range []struct{ name, path, data string }{
		{"source", "source.jsonl", "tampered"},
		{"manifest mapping", "manifest.json", `{"version":1,"kind":"beads-isolated-import","sourceSha256":"ignored","cards":[]}`},
		{"card", "tasks/todo/TASK-2.md", "tampered"},
		{"ledger", "tasks/.task-manager-ids.json", `{"schemaVersion":2,"reserved":[]}`},
		{"unexpected card", "tasks/todo/TASK-3.md", "---\nid: TASK-3\n---\n"},
		{"unexpected hidden file", "tasks/.extra", "extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := verifiedImportFixture(t)
			if err := os.WriteFile(filepath.Join(dir, tc.path), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diag bytes.Buffer
			if code := runBeadsVerifyImport([]string{"--dir", dir, "--json"}, &out, &diag); code != 1 || out.Len() != 0 {
				t.Fatalf("code=%d out=%s err=%s", code, out.String(), diag.String())
			}
		})
	}
}
func TestBeadsVerifyImportRejectsSymlinkAndMissing(t *testing.T) {
	dir := verifiedImportFixture(t)
	card := filepath.Join(dir, "tasks/todo/TASK-2.md")
	if err := os.Remove(card); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if code := runBeadsVerifyImport([]string{"--dir", dir, "--json"}, &out, &diag); code != 1 || out.Len() != 0 {
		t.Fatalf("missing: %d %s", code, diag.String())
	}
	if err := os.Symlink("../done/TASK-1.md", card); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	if code := runBeadsVerifyImport([]string{"--dir", dir, "--json"}, &out, &diag); code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "not regular") {
		t.Fatalf("symlink: %d %s", code, diag.String())
	}
}
func TestBeadsVerifyImportRejectsInvalidArgs(t *testing.T) {
	var out, diag bytes.Buffer
	if code := runBeadsVerifyImport([]string{"--dir", "relative", "--json"}, &out, &diag); code != 2 || out.Len() != 0 {
		t.Fatalf("code=%d", code)
	}
}
