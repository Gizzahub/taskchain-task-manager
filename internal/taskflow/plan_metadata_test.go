package taskflow

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanMetadataSelectedBoard(t *testing.T) {
	const plan = "plan/001-plan.md"
	const child = "todo/002-child.md"
	const extra = "todo/003-extra.md"
	const work = "\ntype: feature\ntitle: child\npriority: P2\n---\n\n## Summary\n\nchild\n\n## Completion Criteria\n\n- [ ] check | verify: human\n"
	// Start with one pending and one completed child. Break one declaration
	// per case so an unrelated schema error cannot satisfy the assertion.
	valid := map[string]string{
		plan:                   "---\nid: PLAN-001\ntype: plan\ntitle: plan\nscope: example\ntarget-date: 2027-01-31\nchildren: [TASK-002, TASK-005]\ntotal-tasks: 2\ncompleted-tasks: 1\nprogress: 50\n---\n\n## Goal\n\nexample\n\n## Children\n\nexample\n",
		child:                  "---\nid: TASK-002\nparent: PLAN-001" + work,
		extra:                  "---\nid: TASK-003\nparent: null" + work,
		"done/005-complete.md": "---\nid: TASK-005\nparent: PLAN-001" + work,
	}
	for _, board := range []string{"tasks", "selected", "done/selected", "_archive/selected", "todo/selected"} {
		for _, tc := range []struct {
			name, change, before, after, owner string
			want                               Finding
		}{
			{name: "valid"},
			{"invalid-parent", child, "PLAN-001", "[PLAN-001]", child,
				Finding{"parent", "Declared parent must be a scalar reference or null"}},
			{"wrong-parent", child, "PLAN-001", "PLAN-099", plan,
				Finding{"children", "Child TASK-002 at " + board + "/" + child + " declares parent \"PLAN-099\", not this plan"}},
			{"unlisted-child", extra, "null", "PLAN-001", extra,
				Finding{"parent", "Declared parent \"PLAN-001\" at " + board + "/" + plan + " does not list this child in children"}},
			{"progress", plan, "progress: 50", "progress: 100", plan,
				Finding{"progress", "Declared progress is 100, want 50 from children"}},
		} {
			t.Run(board+"/"+tc.name, func(t *testing.T) {
				root := t.TempDir()
				for rel, content := range valid {
					if rel == tc.change {
						content = strings.Replace(content, tc.before, tc.after, 1)
					}
					if err := writeFileForTest(root, board+"/"+rel, []byte(content)); err != nil {
						t.Fatal(err)
					}
				}
				check := func(result ValidationResult) {
					t.Helper()
					var want []Finding
					if result.Path == board+"/"+tc.owner {
						want = []Finding{tc.want}
					}
					if !slices.Equal(result.Errors, want) {
						t.Fatalf("%s: got %+v, want %+v", result.Path, result.Errors, want)
					}
				}
				for _, ambient := range []string{"other", board} {
					t.Setenv("TASKS_DIR", ambient)
					results, _, err := ValidateAllInWithTree(t.Context(), root, board, CriterionTree{ProbeDir: root})
					if err != nil || len(results) != len(valid) {
						t.Fatalf("TASKS_DIR=%s: results=%+v err=%v", ambient, results, err)
					}
					for _, result := range results {
						check(result)
					}
					if tc.owner != "" && !slices.ContainsFunc(results, func(r ValidationResult) bool {
						return r.Path == board+"/"+tc.owner
					}) {
						t.Fatalf("missing diagnostic owner %s", tc.owner)
					}
				}
				// Intake validates one existing card on the configured board.
				rel := tc.owner
				if rel == "" {
					rel = plan
				}
				result, err := ValidateExistingCard(t.Context(), root, board+"/"+rel)
				if err != nil || result.Path != board+"/"+rel {
					t.Fatalf("existing card: %+v, %v", result, err)
				}
				check(result)
			})
		}
	}
}
