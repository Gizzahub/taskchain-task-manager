package taskflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func TestValidateAllWithPolicyReportsUnknownFileAsWarning(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "guidance\n")
	writeRoleFixture(t, root, "tasks/unowned.txt", "unowned\n")

	results, structure, _, err := validateAllWithPolicy(context.Background(), root, "tasks", rolePolicy(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || len(structure) != 1 || structure[0].Path != "tasks/unowned.txt" ||
		!structure[0].Valid() || len(structure[0].Warnings) != 1 || structure[0].Warnings[0].Field != "structure" {
		t.Fatalf("results=%+v structure=%+v", results, structure)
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

func TestFileRoleValidationUsesSelectedBoard(t *testing.T) {
	const guide = "selected guidance\n"
	for name, policy := range map[string]boardpolicy.Policy{"v4": rolePolicy(t), "v5": rolePolicyV5(t, guide)} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("TASKS_DIR", "other")
			writeRoleFixture(t, root, "other/todo/002-other.md", "---\nid: TASK-2\ntitle: other\n---\n")
			writeRoleFixture(t, root, "selected/AGENTS.md", guide)
			writeRoleFixture(t, root, "selected/todo/001-selected.md", "---\nid: TASK-1\ntitle: selected\n---\n")
			writeRoleFixture(t, root, "selected/unowned.txt", "unexpected\n")

			got, structure, _, err := validateAllWithPolicy(t.Context(), root, "selected", policy, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].Path != "selected/todo/001-selected.md" || len(structure) != 1 ||
				structure[0].Path != "selected/unowned.txt" || len(structure[0].Warnings) != 1 ||
				structure[0].Warnings[0].Field != "structure" {
				t.Fatalf("selected board cards and structure disagree: %+v, %+v", got, structure)
			}
		})
	}
}

func TestSelectedBoardCitationLocations(t *testing.T) {
	const board = "issue/done/selected"
	const other = "plan/done/other"
	const file = board + "/todo/001-source.md"
	const body = "---\nid: TASK-001\ntype: feature\ntitle: source\nstatus: todo\npriority: P2\n---\n\n## Summary\n\n" +
		"tasks/done/002-target.md tasks/_archive/003-saved.md tasks/todo/004-other.md\n\n" +
		"## Completion Criteria\n\n- [ ] confirmed | verify: human\n"
	root := t.TempDir()
	t.Setenv("TASKS_DIR", other)
	writeRoleFixture(t, root, file, body)
	writeRoleFixture(t, root, board+"/AGENTS.md", "guidance\n")
	writeRoleFixture(t, root, board+"/done/002-target.md", "target\n")
	writeRoleFixture(t, root, board+"/_archive/003-saved.md", "saved\n")
	writeRoleFixture(t, root, other+"/todo/002-target.md", "different zone\n")
	writeRoleFixture(t, root, other+"/todo/004-other.md", "other board only\n")

	got, _, _, err := validateAllWithPolicy(t.Context(), root, board, rolePolicy(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	var source *ValidationResult
	for i := range got {
		if got[i].Path == file {
			source = &got[i]
		}
	}
	if source == nil || len(source.Errors) != 1 || source.Errors[0].Field != "zone_path_citation" ||
		!strings.Contains(source.Errors[0].Message, "004-other.md") {
		t.Fatalf("only the other board's target should be missing: %+v", got)
	}
	for _, warning := range source.Warnings {
		if warning.Field == "zone_path_stale" || warning.Field == "location" {
			t.Fatalf("board path confused with a zone: %+v", warning)
		}
	}

	writeRoleFixture(t, root, other+"/.task-manager-policy.json", "{}")
	var out strings.Builder
	invalid, count, err := ValidateNamed(t.Context(), &out, root, board, []string{file}, CriterionTree{ProbeDir: root})
	if err != nil || invalid != 1 || count != 1 || !strings.Contains(out.String(), "tasks/todo/004-other.md") ||
		strings.Contains(out.String(), "citation names an old zone") {
		t.Fatalf("named validation: invalid=%d errors=%d err=%v output=%s", invalid, count, err, out.String())
	}
}

func TestValidateNamedRejectsSelectedOrphanPolicy(t *testing.T) {
	t.Setenv("TASKS_DIR", "other")
	root := t.TempDir()
	writeRoleFixture(t, root, "selected/todo/001-card.md", "card\n")
	writeRoleFixture(t, root, "selected/.task-manager-policy.json", "{}")
	var out strings.Builder
	_, _, err := ValidateNamed(t.Context(), &out, root, "selected", []string{"selected/todo/001-card.md"}, CriterionTree{ProbeDir: root})
	if _, ok := err.(*BoardUnavailable); !ok || out.Len() != 0 {
		t.Fatalf("expected unavailable board before card output, got %v, %q", err, out.String())
	}
}

func TestNamedValidationSkipsExactDeclaredRoles(t *testing.T) {
	const guide = "---\nid: [malformed\n---\n"
	for name, policy := range map[string]boardpolicy.Policy{"v4": rolePolicy(t), "v5": rolePolicyV5(t, guide)} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("TASKS_DIR", "other")
			writeRoleFixture(t, root, "selected/AGENTS.md", guide)
			writeRoleFixture(t, root, "AGENTS.md", guide)
			writeRoleFixture(t, root, "selected/todo/001-work.md", guide)
			var out strings.Builder
			validate := func(files ...string) (int, int) {
				t.Helper()
				out.Reset()
				invalid, first, err := validateNamedWithPolicy(t.Context(), &out, root, "selected", files, CriterionTree{ProbeDir: root}, policy)
				if err != nil {
					t.Fatal(err)
				}
				return invalid, first
			}
			if invalid, first := validate("selected/AGENTS.md"); invalid != 0 || first != 0 || strings.Contains(out.String(), "Invalid YAML") {
				t.Fatalf("guidance treated as a card: %d, %d, %s", invalid, first, out.String())
			}
			invalid, first := validate(filepath.Join(root, "selected", "AGENTS.md"), "selected/todo/001-work.md")
			if invalid != 1 || first != 1 || !strings.Contains(out.String(), "Summary: 0 valid, 1 invalid (total: 1)") {
				t.Fatalf("wrong card count: %d, %d, %s", invalid, first, out.String())
			}
			if invalid, _ := validate("AGENTS.md"); invalid != 1 {
				t.Fatalf("file outside the board inherited a role: %s", out.String())
			}
			if err := os.Remove(filepath.Join(root, "selected", "AGENTS.md")); err != nil {
				t.Fatal(err)
			}
			writeRoleFixture(t, root, "selected/unrelated.bin", "unrelated")
			if invalid, _ := validate("AGENTS.md"); invalid != 1 || strings.Contains(out.String(), "declared file role is missing") {
				t.Fatalf("outside file inherited a board warning: %s", out.String())
			}
			if invalid, _ := validate("selected/AGENTS.md"); invalid != 0 ||
				!strings.Contains(out.String(), "declared file role is missing") || strings.Contains(out.String(), "unrelated.bin") {
				t.Fatalf("wrong structural warnings: %s", out.String())
			}
		})
	}
}

func TestNamedStructureDotPrefixedBoardPaths(t *testing.T) {
	const guide = "guide\n"
	const fileWarning = "file has no declared task-board role"
	const dirWarning = "directory has no declared task-board file role"
	for name, policy := range map[string]boardpolicy.Policy{"v4": rolePolicy(t), "v5": rolePolicyV5(t, guide)} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeRoleFixture(t, root, "selected/AGENTS.md", guide)
			writeRoleFixture(t, root, "selected/..notes.md", "notes\n")
			writeRoleFixture(t, root, "selected/..draft/001-card.md", "draft\n")
			writeRoleFixture(t, root, "..notes.md", "outside\n")

			for _, tc := range []struct{ file, want string }{
				{"selected/..notes.md", fileWarning},
				{filepath.Join(root, "selected", "..draft", "001-card.md"), dirWarning},
				{"..notes.md", ""},
			} {
				var out strings.Builder
				_, _, err := validateNamedWithPolicy(t.Context(), &out, root, "selected", []string{tc.file}, CriterionTree{ProbeDir: root}, policy)
				if err != nil {
					t.Fatal(err)
				}
				for _, warning := range []string{fileWarning, dirWarning} {
					if strings.Contains(out.String(), warning) != (warning == tc.want) {
						t.Fatalf("%s: expected only %q as structure warning, got %s", tc.file, tc.want, out.String())
					}
				}
			}
		})
	}
}

func TestFileRoleModuleCitationZones(t *testing.T) {
	const guide = "guide\n"
	const board = "done/selected"
	const source = board + "/todo/001-source.md"
	const target = board + "/backend/todo/auth/002-target.md"
	const stale = "tasks/done/002-target.md"
	v4, err := boardpolicy.New(boardpolicy.Declaration{
		Modules:           []string{"backend"},
		FileRolesDeclared: true,
		FileRoles:         []boardpolicy.FileRole{{Path: "AGENTS.md", Kind: boardpolicy.FileRoleGuidance}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, policy := range map[string]boardpolicy.Policy{"v4": v4, "v5": rolePolicyV5(t, guide)} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("TASKS_DIR", "other")
			writeRoleFixture(t, root, board+"/AGENTS.md", guide)
			writeRoleFixture(t, root, target, "---\nid: TASK-002\ntitle: target\n---\n")
			writeRoleFixture(t, root, source, "---\nid: TASK-001\ntype: feature\ntitle: source\nstatus: todo\npriority: P2\n---\n\n## Summary\n\n"+
				"tasks/todo/002-target.md "+stale+"\n\n## Completion Criteria\n\n- [ ] confirmed | verify: human\n")

			got, _, _, err := validateAllWithPolicy(t.Context(), root, board, policy, nil)
			if err != nil {
				t.Fatal(err)
			}
			var sawTarget bool
			var warnings []string
			for _, result := range got {
				if result.Path == target {
					sawTarget = true
				}
				if result.Path == source {
					for _, warning := range result.Warnings {
						if warning.Field == "zone_path_stale" {
							warnings = append(warnings, warning.Message)
						}
					}
				}
			}
			if !sawTarget || len(warnings) != 1 || !strings.Contains(warnings[0], stale) {
				t.Fatalf("expected the original module path and only the done citation to be stale: %+v", got)
			}
			var out strings.Builder
			invalid, _, err := validateNamedWithPolicy(t.Context(), &out, root, board, []string{source}, CriterionTree{ProbeDir: root}, policy)
			if err != nil || invalid != 0 || strings.Count(out.String(), "citation names an old zone") != 1 || !strings.Contains(out.String(), stale) {
				t.Fatalf("named validation: invalid=%d err=%v output=%s", invalid, err, out.String())
			}
		})
	}
}

func TestFileRoleValidationCardTotals(t *testing.T) {
	const guide = "guidance\n"
	const good = "---\nid: TASK-001\ntype: feature\ntitle: source\nstatus: todo\npriority: P2\n---\n\n## Summary\n\nbody\n\n## Completion Criteria\n\n- [ ] confirmed | verify: human\n"
	const bad = "---\nid: [malformed\n---\n"
	const summary = "Summary: 1 valid, 1 invalid (total: 2)"
	for version, policy := range map[string]boardpolicy.Policy{"v4": rolePolicy(t), "v5": rolePolicyV5(t, guide)} {
		t.Run(version, func(t *testing.T) {
			root := t.TempDir()
			tree := CriterionTree{Description: "work tree", ProbeDir: root}
			writeRoleFixture(t, root, "selected/AGENTS.md", guide)
			writeRoleFixture(t, root, "selected/unowned.txt", "external")
			if err := os.Mkdir(filepath.Join(root, "selected", "todo"), 0o755); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			invalid, err := RenderValidatePolicyTree(t.Context(), &out, root, "selected", policy, tree)
			if err != nil || invalid != 0 || !strings.Contains(out.String(), "No task files found") ||
				!strings.Contains(out.String(), "Validating: selected/unowned.txt") ||
				!strings.Contains(out.String(), "empty directory") || strings.Contains(out.String(), "Summary:") ||
				strings.Contains(out.String(), "Valid with") || strings.Contains(out.String(), "Path citations:") {
				t.Fatalf("structure-only board: invalid=%d err=%v output=%s", invalid, err, out.String())
			}

			files := []string{"selected/todo/001-good.md", "selected/todo/002-bad.md"}
			writeRoleFixture(t, root, files[0], good)
			writeRoleFixture(t, root, files[1], bad)
			out.Reset()
			invalid, err = renderValidateAllWithPolicy(t.Context(), &out, root, "selected", policy)
			if err != nil || invalid != 1 || !strings.Contains(out.String(), summary) ||
				strings.Count(out.String(), "Validating: selected/unowned.txt") != 1 {
				t.Fatalf("mixed board: invalid=%d err=%v output=%s", invalid, err, out.String())
			}
			out.Reset()
			invalid, _, err = validateNamedWithPolicy(t.Context(), &out, root, "selected", files, tree, policy)
			if err != nil || invalid != 1 || !strings.Contains(out.String(), summary) || strings.Contains(out.String(), "unowned.txt") {
				t.Fatalf("named cards: invalid=%d err=%v output=%s", invalid, err, out.String())
			}
		})
	}
	t.Run("legacy", func(t *testing.T) {
		root := t.TempDir()
		writeRoleFixture(t, root, "tasks/todo/001-good.md", good)
		writeRoleFixture(t, root, "tasks/todo/002-bad.md", bad)
		writeRoleFixture(t, root, "tasks/unowned.txt", "external")
		var out strings.Builder
		invalid, err := RenderValidateAllIn(t.Context(), &out, root, "tasks")
		if err != nil || invalid != 1 || !strings.Contains(out.String(), summary) || strings.Contains(out.String(), "unowned.txt") {
			t.Fatalf("legacy board: invalid=%d err=%v output=%s", invalid, err, out.String())
		}
	})
}
