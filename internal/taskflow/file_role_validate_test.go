package taskflow

import (
	"context"
	"strings"
	"testing"
)

func TestValidateAllWithPolicyReportsUnknownFileAsWarning(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "guidance\n")
	writeRoleFixture(t, root, "tasks/unowned.txt", "unowned\n")

	results, _, err := validateAllWithPolicy(context.Background(), root, "tasks", rolePolicy(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	var structure *ValidationResult
	cards := 0
	for i := range results {
		result := &results[i]
		if len(result.Warnings) > 0 && result.Warnings[0].Field == "structure" {
			if structure != nil || !result.Valid() {
				t.Fatalf("structure result = %+v", result)
			}
			structure = result
			continue
		}
		cards++
	}
	if cards != 1 || structure == nil || structure.Path != "tasks/unowned.txt" {
		t.Fatalf("results = %+v", results)
	}
}

func TestNamedStructureKeepsAncestorAndDropsSibling(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "guidance\n")
	writeRoleFixture(t, root, "tasks/unowned.txt", "unowned\n")
	writeRoleFixture(t, root, "tasks/todo/stray.txt", "stray\n")
	writeRoleFixture(t, root, "tasks/notes/file.txt", "note\n")
	policy := rolePolicy(t)

	cardOnly, err := namedStructureResults(root, "tasks", policy, []string{"todo/001-card.md"})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range cardOnly {
		if strings.HasSuffix(result.Path, "stray.txt") || strings.HasSuffix(result.Path, "unowned.txt") || strings.Contains(result.Path, "/notes") {
			t.Fatalf("named card included unrelated finding %+v", result)
		}
	}

	notes, err := namedStructureResults(root, "tasks", policy, []string{"notes/file.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) == 0 {
		t.Fatal("ancestor findings missing")
	}
	for _, result := range notes {
		rel := structureFindingRel("tasks", result.Path)
		if !namedStructureApplies(rel, "notes/file.txt") {
			t.Fatalf("finding %s is outside the named path", result.Path)
		}
	}
}

func TestValidateNamedLegacyBoardDoesNotEmitStructure(t *testing.T) {
	root := t.TempDir()
	body := "---\nid: TASK-1\ntype: feature\ntitle: x\npriority: P2\n---\n\n## Summary\n\nbody\n\n## Completion Criteria\n\n- [ ] good | verify: `test -f absent-x`\n"
	writeRoleFixture(t, root, "tasks/todo/001-a.md", body)
	var out strings.Builder
	_, _, err := ValidateNamed(context.Background(), &out, root, "tasks", []string{"tasks/todo/001-a.md"}, CriterionTree{Description: "work tree", ProbeDir: root})
	if err != nil {
		t.Fatal(err)
	}
	rendered := out.String()
	if strings.Contains(rendered, "no declared task-board role") || !strings.Contains(rendered, "Validating: tasks/todo/001-a.md") {
		t.Fatalf("named render = %s", rendered)
	}
}
