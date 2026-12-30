package taskflow

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateSelection(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/002-low.md", cardDoc("TASK-2", "Low", "P3", "M", ""),
		"tasks/todo/001-high.md", cardDoc("TASK-1", "High", "P0", "S", ""),
		"tasks/doing/003-live.md", cardDoc("TASK-3", "Live", "P2", "S", ""),
		"tasks/doing/004-other.md", cardDoc("TASK-4", "Other", "P2", "S", ""),
		"tasks/review/005-a.md", cardDoc("TASK-5", "A", "P2", "S", "depends-on:\n  - TASK-6\n"),
		"tasks/review/006-b.md", cardDoc("TASK-6", "B", "P2", "S", "depends-on:\n  - TASK-5\n"),
		"tasks/issue/007-open.md", issueDoc("ISSUE-7", "Open", ""),
		"tasks/issue/008-shut.md", issueDoc("ISSUE-8", "Shut", "resolution: fixed\n"),
		"tasks/plan/009-plan.md", cardDoc("PLAN-9", "Plan", "P2", "S", ""),
		"tasks/backlog/010-idea.md", cardDoc("BACKLOG-10", "Idea", "P2", "S", ""),
		"tasks/done/011-done.md", cardDoc("TASK-11", "Done", "P2", "S", ""),
	)

	top, err := SelectState(root, "todo-run", nil)
	if err != nil {
		t.Fatal(err)
	}
	if top.Status != "selection-required" || len(top.Candidates) != 1 || top.Candidates[0].ID != "TASK-1" || top.Skill != "" {
		t.Fatalf("todo=%+v", top)
	}
	var text bytes.Buffer
	RenderStateText(&text, top)
	if !strings.Contains(text.String(), "todo-run: selection-required (zone=todo)\n  TASK-1 tasks/todo/001-high.md\n") {
		t.Fatalf("text=%q", text.String())
	}
	if strings.Contains(text.String(), "skill=") {
		t.Fatalf("empty skill was printed: %s", text.String())
	}

	doing, err := SelectState(root, "doing-resume", nil)
	if err != nil || doing.Status != "selection-required" || len(doing.Candidates) != 2 {
		t.Fatalf("doing=%+v %v", doing, err)
	}
	plans, err := SelectState(root, "plan-promote", nil)
	if err != nil || len(plans.Candidates) != 1 || plans.Candidates[0].ID != "PLAN-9" {
		t.Fatalf("plan=%+v %v", plans, err)
	}
	backlog, err := SelectState(root, "backlog-promote", nil)
	if err != nil || len(backlog.Candidates) != 1 || backlog.Candidates[0].Zone != "backlog" {
		t.Fatalf("backlog=%+v %v", backlog, err)
	}

	_, err = SelectState(root, "todo-run", []string{"tasks/doing/003-live.md"})
	if err == nil || !strings.Contains(err.Error(), "is outside todo/") {
		t.Fatalf("outside: %v", err)
	}
	_, err = SelectState(root, "issue-promote", []string{"ISSUE-8"})
	if err == nil || !strings.Contains(err.Error(), "issue is not open:") {
		t.Fatalf("closed: %v", err)
	}
	_, err = SelectState(root, "review-run", []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), "explicit card not found") {
		t.Fatalf("missing: %v", err)
	}
	_, err = SelectState(root, "review-run", []string{"TASK-5", "TASK-6"})
	if err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("cycle: %v", err)
	}
	issue, err := SelectState(root, "issue-promote", nil)
	if err != nil || len(issue.Candidates) != 1 || issue.Candidates[0].ID != "ISSUE-7" {
		t.Fatalf("issue=%+v %v", issue, err)
	}
	if issue.Candidates[0].Description != "Keep." || len(issue.Candidates[0].DependsOn) != 0 {
		t.Fatalf("candidate description/deps: %+v", issue.Candidates[0])
	}
}

func TestIntakeRefusesTodoHandoffOutsideImplementation(t *testing.T) {
	for _, tc := range []struct {
		name, fields, reason string
	}{
		{"external", "execution-mode: external\n", "assigned route"},
		{"decision", "execution-mode: decision\nneeds-human: true\n", "assigned route"},
		{"human", "needs-human: true\n", "assigned route"},
		{"legacy agent", "agent: human\n", "assigned route"},
		{"legacy tier", "exec-tier: ' Human '\n", "assigned route"},
		{"inherited human", "<<: {needs-human: true}\n", "assigned route"},
		{"invalid human", "needs-human: \"false\"\n", "correct the frontmatter"},
		{"invalid mode", "execution-mode: unknown\n", "correct the frontmatter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			const held = "tasks/todo/001-owner.md"
			writeCards(t, root, held, cardDoc("TASK-1", "Owner", "P0", "S", tc.fields))
			only, err := SelectState(root, "todo-run", nil)
			if err != nil || only.Status != "empty" || len(only.Candidates) != 0 {
				t.Fatalf("held only: %+v, %v", only, err)
			}
			writeCards(t, root, "tasks/todo/002-work.md", cardDoc("TASK-2", "Work", "P3", "M", ""))
			top, err := SelectState(root, "todo-run", nil)
			if err != nil || len(top.Candidates) != 1 || top.Candidates[0].ID != "TASK-2" {
				t.Fatalf("ranked handoff: %+v, %v", top, err)
			}
			work, err := SelectState(root, "todo-run", []string{"TASK-2"})
			if err != nil || work.Status != "agent-handoff" || len(work.Candidates) != 1 || work.Candidates[0].ID != "TASK-2" {
				t.Fatalf("explicit implementation: %+v, %v", work, err)
			}
			for _, selected := range [][]string{{"TASK-1"}, {"TASK-2", held}} {
				got, err := SelectState(root, "todo-run", selected)
				if got != nil || err == nil || !strings.Contains(err.Error(), held) || !strings.Contains(err.Error(), tc.reason) {
					t.Fatalf("explicit %v: %+v, %v", selected, got, err)
				}
			}
		})
	}
}

func TestIntakeRefusesUnresolvedTodoDependencies(t *testing.T) {
	for _, storage := range []string{"done", "archive/done", "_archive/done"} {
		t.Run(storage, func(t *testing.T) {
			root := t.TempDir()
			writeCards(t, root,
				"tasks/todo/001-held.md", cardDoc("TASK-1", "Held", "P0", "S", "depends-on: [TASK-3, TASK-9, task-4]\n"),
				"tasks/todo/002-ready.md", cardDoc("TASK-2", "Ready", "P3", "M", "depends-on: [TASK-4]\n"),
				"tasks/blocked/003-blocked.md", cardDoc("TASK-3", "Blocked", "P1", "M", ""),
				"tasks/"+storage+"/004-done.md", cardDoc("TASK-4", "Done", "P1", "M", ""),
			)
			top, err := SelectState(root, "todo-run", nil)
			if err != nil || len(top.Candidates) != 1 || top.Candidates[0].ID != "TASK-2" {
				t.Fatalf("expected only ready work: %+v, %v", top, err)
			}
			result, err := SelectState(root, "todo-run", []string{"TASK-2", "TASK-1"})
			if result != nil || err == nil {
				t.Fatalf("unexpected partial handoff: %+v, %v", result, err)
			}
			for _, id := range []string{"TASK-3", "TASK-9", "task-4"} {
				if !strings.Contains(err.Error(), id) {
					t.Errorf("missing dependency %q in %v", id, err)
				}
			}
		})
	}
}

func TestStateSelectionUsesDeclaredZoneSkill(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root, "tasks/todo/001-one.md", cardDoc("TASK-1", "One", "P2", "S", ""))
	if err := os.WriteFile(filepath.Join(root, "ce-tasks.yaml"), []byte("card-dialect:\n  zones: [todo]\ntask-board:\n  zone-skills:\n    todo: task.todo-resolve\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := SelectState(root, "todo-run", []string{"TASK-1"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Skill != "task.todo-resolve" || result.Status != "agent-handoff" {
		t.Fatalf("result=%+v", result)
	}
	var text bytes.Buffer
	RenderStateText(&text, result)
	if !strings.Contains(text.String(), "zone=todo, skill=task.todo-resolve") {
		t.Fatalf("text=%q", text.String())
	}
}

func TestStateSelectionRejectsInvalidZoneSkillDeclaration(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root, "tasks/todo/001-one.md", cardDoc("TASK-1", "One", "P2", "S", ""))
	if err := os.WriteFile(filepath.Join(root, "ce-tasks.yaml"), []byte("task-board: {zone-skills: {unknown: task.unknown}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectState(root, "todo-run", nil); err == nil || !strings.Contains(err.Error(), "undeclared zone") {
		t.Fatalf("err=%v", err)
	}
}

func TestStateDuplicateIDAndArchiveHidden(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/001-a.md", cardDoc("TASK-1", "A", "P2", "S", ""),
		"tasks/todo/002-b.md", cardDoc("TASK-1", "B", "P2", "S", ""),
		"tasks/_archive/done/003-old.md", cardDoc("TASK-3", "Old", "P2", "S", ""),
	)
	_, err := SelectState(root, "todo-run", nil)
	if err == nil || !strings.Contains(err.Error(), "duplicate card ID TASK-1:") {
		t.Fatalf("duplicate: %v", err)
	}
	root = t.TempDir()
	writeCards(t, root, "tasks/_archive/done/003-old.md", cardDoc("TASK-3", "Old", "P2", "S", ""))
	_, err = SelectState(root, "done-finalize", []string{"TASK-3"})
	if err == nil || !strings.Contains(err.Error(), "explicit card not found") {
		t.Fatalf("archive was visible: %v", err)
	}
}

func TestStateUnreadableCardFailsTheCommand(t *testing.T) {
	root := t.TempDir()
	path := "tasks/todo/001-secret.md"
	writeCards(t, root, path, cardDoc("TASK-1", "Secret", "P2", "S", ""))
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.Chmod(full, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(full, 0o644) })
	if _, err := os.ReadFile(full); err == nil {
		t.Skip("this account can still read a mode-0 file")
	}
	_, err := SelectState(root, "todo-run", nil)
	if err == nil {
		t.Fatal("an unreadable card was skipped")
	}
}
