package taskflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBindCriterionRecord(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	gitInitForTest(t, root)
	cardRel := "tasks/todo/007-example.md"
	body := "---\nid: TASK-007\ntitle: Example\n---\n\n## Completion Criteria\n\n- [x] done | verify: `true`\n- [ ] one | verify: `touch executed-marker`\n- [ ] a person reads the note\n"
	if err := writeFileForTest(root, cardRel, []byte(body)); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "add", "tasks")
	gitAt(t, root, "commit", "-qm", "add card")
	commit := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	plan, err := PlanCriteria(ctx, root, "tasks", commit, "TASK-007", "")
	if err != nil || len(plan.Criteria) != 1 {
		t.Fatalf("plan = %#v, %v", plan, err)
	}
	target := CriterionEvidenceTarget{
		Repository: "example/project", Commit: commit, CardID: plan.CardID,
		Digest: plan.Criteria[0].Digest, Runner: "example-ci", Platform: "linux/arm64",
	}
	later := time.Now().Add(2 * time.Second).Format(time.RFC3339)
	cardPath := filepath.Join(root, filepath.FromSlash(cardRel))
	before, err := os.ReadFile(cardPath)
	if err != nil {
		t.Fatal(err)
	}
	zero, one := 0, 1

	t.Run("pass", func(t *testing.T) {
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, later, true, &zero, "", "clean"))
		verified, err := BindCriterionRecord(ctx, root, "tasks", target, raw)
		if err != nil || verified.Status != "pass" || !verified.Accepted || len(verified.ReceiptSHA256) != 64 {
			t.Fatalf("verified = %#v, %v", verified, err)
		}
		after, err := os.ReadFile(cardPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatal("binding changed the card")
		}
		if _, err := os.Stat(filepath.Join(root, "executed-marker")); !os.IsNotExist(err) {
			t.Fatal("binding executed the criterion command")
		}
	})
	for _, status := range []struct {
		name        string
		executed    bool
		exit        *int
		disposition string
	}{
		{"fail", true, &one, ""},
		{"not-run", false, nil, "not-run"},
		{"skipped", false, nil, "skipped"},
	} {
		t.Run(status.name, func(t *testing.T) {
			raw := fixtureJSON(t, executionRecord(target, plan.Tree, later, status.executed, status.exit, status.disposition, "clean"))
			verified, err := BindCriterionRecord(ctx, root, "tasks", target, raw)
			if err != nil || verified.Status != status.name || verified.Accepted {
				t.Fatalf("verified = %#v, %v", verified, err)
			}
		})
	}
	t.Run("contradiction", func(t *testing.T) {
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, later, true, &zero, "skipped", "clean"))
		if _, err := BindCriterionRecord(ctx, root, "tasks", target, raw); err == nil {
			t.Fatal("contradictory record accepted")
		}
	})
	t.Run("supplied status", func(t *testing.T) {
		raw := append([]byte(`{"status":"pass",`), fixtureJSON(t, executionRecord(target, plan.Tree, later, true, &zero, "", "clean"))[1:]...)
		if _, err := BindCriterionRecord(ctx, root, "tasks", target, raw); err == nil {
			t.Fatal("caller status accepted")
		}
	})
	t.Run("commit mismatch", func(t *testing.T) {
		other := strings.Repeat("a", len(commit))
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, later, true, &zero, "", "clean"))
		moved := target
		moved.Commit = other
		if _, err := BindCriterionRecord(ctx, root, "tasks", moved, raw); err == nil {
			t.Fatal("mismatched commit accepted")
		}
	})
	t.Run("criterion changed", func(t *testing.T) {
		changed := strings.Replace(body, "one | verify:", "two | verify:", 1)
		if err := os.WriteFile(cardPath, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		gitAt(t, root, "add", "tasks")
		gitAt(t, root, "commit", "-qm", "change criterion")
		next := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
		moved := target
		moved.Commit = next
		raw := fixtureJSON(t, executionRecord(moved, plan.Tree, later, true, &zero, "", "clean"))
		if _, err := BindCriterionRecord(ctx, root, "tasks", moved, raw); err == nil {
			t.Fatal("changed criterion accepted")
		}
	})
	t.Run("dirty worktree", func(t *testing.T) {
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, later, true, &zero, "", "dirty"))
		if _, err := BindCriterionRecord(ctx, root, "tasks", target, raw); err == nil || !strings.Contains(err.Error(), "dirty") {
			t.Fatalf("dirty record err = %v", err)
		}
	})
	t.Run("finished before commit", func(t *testing.T) {
		early := time.Now().Add(-time.Hour).Format(time.RFC3339)
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, early, true, &zero, "", "clean"))
		if _, err := BindCriterionRecord(ctx, root, "tasks", target, raw); err == nil || !strings.Contains(err.Error(), "before") {
			t.Fatalf("early record err = %v", err)
		}
	})
	t.Run("same second", func(t *testing.T) {
		dated := strings.TrimSpace(gitAt(t, root, "log", "-1", "--format=%cI", commit))
		raw := fixtureJSON(t, executionRecord(target, plan.Tree, dated, true, &zero, "", "clean"))
		if _, err := BindCriterionRecord(ctx, root, "tasks", target, raw); err == nil || !strings.Contains(err.Error(), "second") {
			t.Fatalf("same-second record err = %v", err)
		}
	})
}

func executionRecord(target CriterionEvidenceTarget, tree, finished string, executed bool, exitCode *int, disposition, worktree string) criterionExecutionRecord {
	return criterionExecutionRecord{
		Version: 1, Repository: target.Repository, Commit: target.Commit, Tree: tree,
		CardID: target.CardID, Digest: target.Digest, Runner: target.Runner, RunID: "run-1",
		Platform: target.Platform, Finished: finished, Worktree: worktree,
		Executed: executed, ExitCode: exitCode, Disposition: disposition,
	}
}
