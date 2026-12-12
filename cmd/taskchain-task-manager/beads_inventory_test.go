package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBeadsInventoryPreservesUnmappedData(t *testing.T) {
	source := `{"id":"bd-1","status":"in_progress","assignee":"alice","dependencies":[{"issue_id":"bd-1","depends_on_id":"bd-2","type":"blocks"}],"metadata":{"large":9007199254740993}}` + "\n" + `{"id":"bd-2","custom":{"x":true}}` + "\n"
	report, err := inventoryBeads(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	if report.ImportReady || len(report.Entries) != 2 || report.Entries[0].ExternalID != "bd-1" {
		t.Fatalf("unexpected report: %+v", report)
	}
	got := report.Entries[0]
	for _, want := range []string{"mapping_required", "assignee_not_claim", "status_mapping_unresolved", "dependency_mapping_unresolved"} {
		if !containsFinding(got.Findings, want) {
			t.Errorf("missing %s: %v", want, got.Findings)
		}
	}
	if !bytes.Contains(got.Record, []byte("9007199254740993")) || !bytes.Contains(got.Record, []byte(`"depends_on_id":"bd-2"`)) {
		t.Fatalf("data lost: %s", got.Record)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte("9007199254740993")) {
		t.Fatalf("output lost integer precision: %s", encoded)
	}
}
func containsFinding(findings []string, want string) bool {
	for _, f := range findings {
		if f == want {
			return true
		}
	}
	return false
}

func TestBeadsInventoryRejectsMalformedBeforeOutput(t *testing.T) {
	for _, source := range []string{`{"id":"a","id":"b"}`, `{"id":"a","metadata":{"x":1,"x":2}}`, `{"id":"a"} {}`, `[]`, "{\"id\":\"\xff\"}", "\n"} {
		t.Run(source, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "input.jsonl")
			if err := os.WriteFile(file, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			var out, diag bytes.Buffer
			if code := run([]string{"beads-inventory", "--file", file, "--json"}, &out, &diag); code != 1 || out.Len() != 0 {
				t.Fatalf("code=%d out=%q err=%q", code, &out, &diag)
			}
		})
	}
}
func TestBeadsInventoryFlagsDuplicateAndMissingIDs(t *testing.T) {
	report, err := inventoryBeads(strings.NewReader("{\"id\":\"a\"}\n{\"id\":\"a\"}\n{\"id\":null}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !containsFinding(report.Entries[0].Findings, "duplicate_id") || !containsFinding(report.Entries[1].Findings, "duplicate_id") || !containsFinding(report.Entries[2].Findings, "missing_or_invalid_id") {
		t.Fatalf("findings: %+v", report.Entries)
	}
}

func TestBeadsInventoryUnicodeAndJSONWhitespace(t *testing.T) {
	for _, source := range []string{
		`{"id":"\ud800"}`,
		`{"id":"\udc00"}`,
		`{"id":"\ud800\u0061"}`,
		`{"\ud800":1}`,
		"\u00a0{\"id\":\"a\"}",
		"{\"id\":\"a\"}\u00a0",
	} {
		if _, err := inventoryBeads(strings.NewReader(source)); err == nil {
			t.Errorf("accepted %q", source)
		}
	}
	for _, source := range []string{
		" \t{\"id\":\"a\"}\r\n",
		`{"id":"\ud83d\ude00"}`,
		`{"id":"\ufffd"}`,
		`{"id":"\\ud800"}`,
	} {
		if _, err := inventoryBeads(strings.NewReader(source)); err != nil {
			t.Errorf("rejected %q: %v", source, err)
		}
	}
}

func TestBeadsInventoryLineLimitIncludesWhitespace(t *testing.T) {
	if _, err := inventoryBeads(strings.NewReader(strings.Repeat(" ", beadsLineLimit) + `{}`)); err == nil {
		t.Fatal("accepted oversized line")
	}
	if _, err := inventoryBeads(strings.NewReader(`{}` + strings.Repeat(" ", beadsLineLimit-2) + "\r\n")); err != nil {
		t.Fatalf("rejected maximum CRLF line: %v", err)
	}
}
