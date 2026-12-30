package taskflow

import (
	"reflect"
	"testing"
)

func TestPlanMetadataSelectedBoard(t *testing.T) {
	for _, board := range []string{"tasks", "selected", "done/selected", "_archive/selected", "todo/selected"} {
		t.Run(board, func(t *testing.T) {
			root := t.TempDir()
			const plan = "plan/001-plan.md"
			const wrong = "todo/002-wrong.md"
			const malformed = "todo/003-array.md"
			const missing = "todo/004-missing.md"
			const work = "\ntype: feature\ntitle: child\npriority: P2\n---\n\n## Summary\n\nchild\n\n## Completion Criteria\n\n- [ ] check | verify: human\n"
			for rel, content := range map[string]string{
				plan:                   "---\nid: PLAN-001\ntype: plan\ntitle: plan\nscope: example\ntarget-date: 2027-01-31\nchildren: [TASK-002, TASK-005]\ntotal-tasks: 2\ncompleted-tasks: 1\nprogress: 100\n---\n\n## Goal\n\nexample\n\n## Children\n\nexample\n",
				wrong:                  "---\nid: TASK-002\nparent: PLAN-099" + work,
				malformed:              "---\nid: TASK-003\nparent: [PLAN-001]" + work,
				missing:                "---\nid: TASK-004\nparent: PLAN-001" + work,
				"done/005-complete.md": "---\nid: TASK-005\nparent: PLAN-001" + work,
			} {
				if err := writeFileForTest(root, board+"/"+rel, []byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			want := map[string][]Finding{
				board + "/" + plan: {
					{"children", "Child TASK-002 at " + board + "/" + wrong + " declares parent \"PLAN-099\", not this plan"},
					{"progress", "Declared progress is 100, want 50 from children"},
				},
				board + "/" + malformed: {{"parent", "Declared parent must be a scalar reference or null"}},
				board + "/" + missing:   {{"parent", "Declared parent \"PLAN-001\" at " + board + "/" + plan + " does not list this child in children"}},
			}
			for _, ambient := range []string{"other", board} {
				t.Setenv("TASKS_DIR", ambient)
				results, _, err := ValidateAllInWithTree(t.Context(), root, board, CriterionTree{ProbeDir: root})
				if err != nil {
					t.Fatal(err)
				}
				got := make(map[string][]Finding)
				for _, result := range results {
					if len(result.Errors) > 0 {
						got[result.Path] = result.Errors
					}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("TASKS_DIR=%s: got %+v, want %+v", ambient, got, want)
				}
			}
			// Existing-card intake reads the configured board, including its prefix.
			result, err := ValidateExistingCard(t.Context(), root, board+"/"+plan)
			if err != nil || !reflect.DeepEqual(result.Errors, want[board+"/"+plan]) {
				t.Fatalf("existing plan: %+v, %v", result, err)
			}
		})
	}
}
