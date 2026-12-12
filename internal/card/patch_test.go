package card

import (
	"strings"
	"testing"
)

func TestMigrationHeaderBytes(t *testing.T) {
	raw := []byte("---\r\nid: '팀 A'\r\nrelated: [문서, \"OLD\"] # note\r\n---\r\nBody\n")
	_, got, err := MigrationHeaders(raw, "TASK-101", map[string][]string{"related": {"문서", "TASK-102"}})
	if err != nil || string(got) != "id: TASK-101\r\nrelated: [문서, TASK-102] # note\r\nlegacy-id: '팀 A'\r\n" {
		t.Fatal(string(got), err)
	}
	for _, id := range []string{"&old NAME", "!!str NAME", "|\n  NAME"} {
		_, _, err := MigrationHeaders([]byte("---\nid: "+id+"\n---\n"), "TASK-101", map[string][]string{})
		if err == nil {
			t.Fatal("unsupported spelling accepted", strings.TrimSpace(id))
		}
	}
}
