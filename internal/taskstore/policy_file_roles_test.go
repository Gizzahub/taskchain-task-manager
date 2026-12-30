package taskstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReaderOnlyFileRolesCannotActivateOrRevise(t *testing.T) {
	for _, version := range []string{"4", "5"} {
		t.Run(version, func(t *testing.T) { testReaderOnlyFileRoles(t, version) })
	}
}

func testReaderOnlyFileRoles(t *testing.T, version string) {
	t.Helper()
	raw := []byte("schema-version: " + version + "\nboard-policy:\n  modules: []\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: []\n    templates: []\n")
	for _, mode := range []struct {
		name           string
		resume, shared bool
	}{
		{name: "local/initial"},
		{name: "local/resume", resume: true},
		{name: "all-worktrees/initial", shared: true},
		{name: "all-worktrees/resume", resume: true, shared: true},
	} {
		for _, operation := range []string{"activate", "revise"} {
			t.Run(mode.name+"/"+operation, func(t *testing.T) {
				dir := t.TempDir()
				sentinel := filepath.Join(dir, "keep.bin")
				if err := os.WriteFile(sentinel, []byte("unchanged"), 0600); err != nil {
					t.Fatal(err)
				}
				var err error
				switch operation {
				case "activate":
					_, err = ActivatePolicy(dir, raw, PolicyActivationOptions{Resume: mode.resume, AllWorktrees: mode.shared})
				case "revise":
					_, err = RevisePolicy(dir, raw, PolicyRevisionOptions{
						ExpectedAuthorityID: strings.Repeat("a", 32), ExpectedDigest: strings.Repeat("b", 64),
						Resume: mode.resume, AllWorktrees: mode.shared,
					})
				}
				if err == nil || !strings.Contains(err.Error(), "reader-only") {
					t.Fatalf("want reader-only refusal, got %v", err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 1 || entries[0].Name() != "keep.bin" {
					t.Fatalf("refusal mutated board: %v", entries)
				}
				content, err := os.ReadFile(sentinel)
				if err != nil || string(content) != "unchanged" {
					t.Fatalf("refusal changed sentinel: %q %v", content, err)
				}
			})
		}
	}
}
