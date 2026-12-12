package githistory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationPatchRoundTrip(t *testing.T) {
	dir := historyRepo(t)
	file := "tasks/todo/12-a.md"
	before := "---\nid: 'OLD-A' # keep\nrelated: [OLD-B, OLD-B, ADR-001]\ntitle: OLD-B\n---\nOLD-A and OLD-B\n"
	historyCard(t, dir, file, before)
	historyCard(t, dir, "tasks/todo/b.md", "---\nid: OLD-B\nparent: OLD-A\n---\n")
	historyCard(t, dir, "tasks/todo/c.md", "---\nid: TASK-001\ndepends-on:\n  - OLD-A\n---\n")
	historyCommit(t, dir)
	ctx := context.Background()
	report, err := Scan(ctx, dir, "tasks")
	if err != nil {
		t.Fatal(err)
	}
	p, err := PlanWithPatch(ctx, dir, "tasks", "refs/heads/fixture", report, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Patch, "OLD-A and OLD-B") || strings.Count(p.Patch, "diff --git ") != 3 {
		t.Fatal(p.Patch)
	}
	patch := filepath.Join(t.TempDir(), "migration.patch")
	if err := os.WriteFile(patch, []byte(p.Patch), 0600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "apply", "--index", patch)
	after := gitTest(t, dir, "show", ":tasks/todo/002-a.md")
	if !strings.Contains(after, "id: TASK-002 # keep\nrelated: [TASK-003, TASK-003, ADR-001]\ntitle: OLD-B\nlegacy-id: 'OLD-A'") {
		t.Fatal(after)
	}
	gitTest(t, dir, "apply", "--reverse", "--index", patch)
	if gitTest(t, dir, "status", "--porcelain") != "" {
		t.Fatal("rollback was not byte-exact")
	}
}

func TestMigrationPatchRejectsUnresolved(t *testing.T) {
	p := Migration{References: []Reference{{TargetKind: "unresolved"}}}
	if err := p.renderPatch(nil); err == nil {
		t.Fatal("accepted unresolved reference")
	}
}

func TestMigrationPatchRejectsUnsupportedCEIdentity(t *testing.T) {
	for _, id := range []string{"FEEDBACK-123", "TASK-1000"} {
		if err := (&Migration{}).renderPatch([]migrationCard{{id: id}}); err == nil {
			t.Fatal(id)
		}
	}
}
