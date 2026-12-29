package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compactFixture() (bundle, bundle) {
	legacy := bundle{}
	for _, short := range []string{"discovery", "intake", "planning", "workspace", "autonomous", "lifecycle"} {
		name := "task-manager-" + short
		legacy[name] = files{"SKILL.md": "---\nname: " + name + "\n---\n# " + short + "\n"}
	}
	legacy["task-manager-intake"]["references/classification.md"] = "classification"
	legacy["task-manager-intake"]["SKILL.md"] += "[classify](references/classification.md)\n"
	legacy["task-manager-workspace"]["assets/workspace/example.json"] = "{}"
	legacy["task-manager-workspace"]["SKILL.md"] += "[example](assets/workspace/example.json)\n"
	legacy["task-manager-autonomous"]["SKILL.md"] += "[run](references/execution.md)\n"
	legacy["task-manager-autonomous"]["references/execution.md"] = "[plan](../../task-manager-planning/SKILL.md#group)\n"
	legacy["task-manager-planning"]["SKILL.md"] += "[discovery](../task-manager-discovery/SKILL.md) [local](#group) [web](https://example.org)\n"
	profile := bundle{
		"task":         {"SKILL.md": "---\nname: task\n---\n[plan](../../../skills/task-manager-planning/SKILL.md)"},
		"task-execute": {"SKILL.md": "---\nname: task-execute\n---\n[run](../../../skills/task-manager-autonomous/SKILL.md)"},
	}
	return legacy, profile
}

func TestCompactProjection(t *testing.T) {
	legacy, profile := compactFixture()
	got, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["task"]["assets/workspace/example.json"] != "{}" {
		t.Fatalf("unexpected layout: %v", got)
	}
	for name, want := range map[string]string{
		"task/references/intake.md":             "# intake\n[classify](classification.md)\n",
		"task/references/workspace.md":          "# workspace\n[example](../assets/workspace/example.json)\n",
		"task/references/planning.md":           "# planning\n[discovery](discovery.md) [local](#group) [web](https://example.org)\n",
		"task-execute/references/autonomous.md": "# autonomous\n[run](execution.md)\n",
		"task-execute/references/execution.md":  "[plan](../../task/references/planning.md#group)\n",
	} {
		owner, rel, _ := strings.Cut(name, "/")
		if got[owner][rel] != want {
			t.Errorf("%s: got %q, want %q", name, got[owner][rel], want)
		}
	}
}

func TestCompactProductFiles(t *testing.T) {
	legacy := bundle{}
	for short := range compactOwners {
		name := "task-manager-" + short
		source, err := inspect(filepath.Join("..", "..", "skills", name))
		if err != nil {
			t.Fatal(err)
		}
		legacy[name] = source
	}
	if err := validate(legacy); err != nil {
		t.Fatal(err)
	}
	profile := bundle{}
	for _, name := range []string{"task", "task-execute"} {
		source, err := inspect(filepath.Join("..", "..", "skill-profiles", "compact", name))
		if err != nil {
			t.Fatal(err)
		}
		profile[name] = source
	}
	projected, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	for name, procedures := range map[string][]string{
		"task":         {"audit.md", "classification.md"},
		"task-execute": {"triage.md", "review.md", "disposition.md"},
	} {
		for _, procedure := range procedures {
			ref := "references/" + procedure
			if projected[name][ref] == "" || !strings.Contains(projected[name]["SKILL.md"], "]("+ref) {
				t.Errorf("%s must expose the installed %s", name, ref)
			}
		}
	}
	if !strings.Contains(projected["task-execute"]["SKILL.md"], "](references/disposition.md#board-wide-finalization)") {
		t.Error("missing board-wide finalization handoff")
	}
	for short, owner := range compactOwners {
		body := projected[owner]["references/"+short+".md"]
		if body == "" || strings.HasPrefix(body, "---\n") {
			t.Fatalf("invalid procedure %s", short)
		}
	}
	for rel, content := range legacy["task-manager-workspace"] {
		if strings.HasPrefix(rel, "assets/") && projected["task"][rel] != content {
			t.Errorf("changed workspace asset %s", rel)
		}
	}
}

func TestCompactAllowsUnrelatedTaskSkill(t *testing.T) {
	root := t.TempDir()
	other := files{"SKILL.md": "another product", "references/planning.md": "instructions"}
	if err := stage(filepath.Join(root, "task"), other); err != nil {
		t.Fatal(err)
	}
	legacy, _ := compactFixture()
	if err := deploy(root, nil, legacy, true); err != nil {
		t.Fatal(err)
	}
	if err := check(filepath.Join(root, "task"), other); err != nil {
		t.Fatal(err)
	}
}

func TestCompactRejectsInvalidSources(t *testing.T) {
	for name, change := range map[string]func(bundle, bundle){
		"missing bundle":         func(b, _ bundle) { delete(b, "task-manager-intake") },
		"missing classification": func(b, _ bundle) { delete(b["task-manager-intake"], "references/classification.md") },
		"missing profile":        func(_, p bundle) { delete(p, "task-execute") },
		"extra profile file":     func(_, p bundle) { p["task"]["extra.md"] = "extra" },
		"missing link":           func(b, _ bundle) { b["task-manager-intake"]["SKILL.md"] += "[bad](absent.md)" },
		"collision":              func(b, _ bundle) { b["task-manager-intake"]["references/planning.md"] = "new" },
		"unexpected asset":       func(b, _ bundle) { b["task-manager-autonomous"]["asset.json"] = "{}" },
	} {
		t.Run(name, func(t *testing.T) {
			legacy, profile := compactFixture()
			change(legacy, profile)
			if _, err := compact(legacy, profile); err == nil {
				t.Fatal("accepted invalid compact input")
			}
		})
	}
}

func TestCompactDeployment(t *testing.T) {
	legacy, profile := compactFixture()
	old, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	legacy["task-manager-intake"]["references/classification.md"] = "updated"
	next, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := deploy(root, nil, old, true); err != nil {
		t.Fatal(err)
	}
	if err := deploy(root, old, next, true); err != nil {
		t.Fatal(err)
	}
	assertInstalled(t, root, next)
	if err := deploy(root, next, old, true); err != nil {
		t.Fatal(err)
	}
	assertInstalled(t, root, old)
	if err := deploy(root, nil, legacy, true); err == nil {
		t.Fatal("accepted legacy install over compact")
	}
	legacyRoot := t.TempDir()
	if err := deploy(legacyRoot, nil, legacy, true); err != nil {
		t.Fatal(err)
	}
	if err := deploy(legacyRoot, nil, old, true); err == nil {
		t.Fatal("accepted compact install over legacy")
	}
	assertInstalled(t, legacyRoot, legacy)
	if err := os.WriteFile(filepath.Join(root, "task-execute", ".local"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := deploy(root, old, next, true); err == nil {
		t.Fatal("accepted local edit")
	}
	if err := check(filepath.Join(root, "task"), old["task"]); err != nil {
		t.Fatal(err)
	}
}

func TestCompactRefusesLinkedLayout(t *testing.T) {
	legacy, profile := compactFixture()
	projected, err := compact(legacy, profile)
	if err != nil {
		t.Fatal(err)
	}
	installed := t.TempDir()
	if err := deploy(installed, nil, projected, true); err != nil {
		t.Fatal(err)
	}
	for name := range projected {
		root := t.TempDir()
		if err := os.Symlink(filepath.Join(installed, name), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		if err := deploy(root, nil, legacy, true); err == nil {
			t.Fatal("accepted linked compact layout")
		}
		assertInstalled(t, installed, projected)
	}
}
