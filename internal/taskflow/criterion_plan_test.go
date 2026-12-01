package taskflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCriterionPlanReadsOnlyThePinnedCommit(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	card := filepath.Join(root, "tasks", "todo", "007-example.md")
	if err := os.MkdirAll(filepath.Dir(card), 0755); err != nil {
		t.Fatal(err)
	}
	body := "---\nid: TASK-007\ntitle: Example\n---\n\n## Completion Criteria\n\n" +
		"- [ ] one | verify: `touch should-not-run`\n" +
		"- [x] checked | verify: `false`\n" +
		"- [>] deferred | verify: `false`\n" +
		"- [ ] human | verify: human\n"
	if err := os.WriteFile(card, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "add", "tasks")
	gitAt(t, root, "commit", "-qm", "add card")
	commit := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	if err := os.WriteFile(card, []byte(strings.Replace(body, "one", "mutated", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanCriteria(context.Background(), root, "tasks", commit, "TASK-7", "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.CardID != "TASK-007" || plan.Commit != commit || len(plan.Criteria) != 1 ||
		!strings.HasPrefix(plan.Criteria[0].Text, "one ") {
		t.Fatalf("unexpected committed criterion: %#v", plan)
	}
	known, err := PlanCriteria(context.Background(), root, "tasks", commit, "TASK-007", plan.Criteria[0].Digest)
	if err != nil || len(known.Criteria) != 1 || known.Criteria[0] != plan.Criteria[0] {
		t.Fatalf("select by digest: %#v, %v", known, err)
	}
	if _, err := os.Stat(filepath.Join(root, "should-not-run")); !os.IsNotExist(err) {
		t.Fatalf("planning executed card command: %v", err)
	}
	if _, err := PlanCriteria(context.Background(), root, "tasks", "HEAD", "TASK-007", ""); err == nil {
		t.Fatal("symbolic commit was accepted")
	}
	if _, err := PlanCriteria(context.Background(), root, "tasks", commit, "TASK-007", strings.Repeat("0", 64)); err == nil {
		t.Fatal("nonmatching digest was accepted")
	}
}

func TestCriterionPlanRefusesDuplicateCriterion(t *testing.T) {
	body := "## Completion Criteria\n\n- [ ] same | verify: `true`\n- [ ] same | verify: `true`\n"
	if _, err := selectUncheckedCriteria("TASK-007", body, ""); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("duplicate criterion: %v", err)
	}
}
