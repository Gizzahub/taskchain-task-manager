package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

func inspectCLI(t *testing.T, args ...string) taskflow.Inspection {
	t.Helper()
	var out, diag bytes.Buffer
	if n := runTask(args, &out, &diag); n != 0 || diag.Len() != 0 {
		t.Fatalf("%v: %d %s", args, n, diag.String())
	}
	var r taskflow.Inspection
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBoardInspectionRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "/invalid")
	t.Setenv("TASKCHAIN_TRACKER", "")
	for _, mode := range []string{"discover", "diagnose"} {
		for _, tracker := range []string{"unknown", "external", "none"} {
			r := inspectCLI(t, mode, "--tracker", tracker, "--json")
			if r.Tracker != tracker || r.Coverage != "not-scanned" || len(r.Cards) != 0 || len(r.Signals) != 0 {
				t.Fatal(r)
			}
		}
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if err := os.WriteFile("tasks", []byte("not a board"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := inspectCLI(t, "discover"); r.Tracker != "unknown" || len(r.Signals) != 1 {
		t.Fatal(r)
	}
	t.Setenv("TASKCHAIN_TRACKER", "external")
	if r := inspectCLI(t, "diagnose"); len(r.Signals) != 0 {
		t.Fatal(r)
	}
	t.Setenv("TASKS_DIR", "tasks")
	for _, args := range [][]string{{"diagnose", "--tracker", "local"}, {"discover", "--tracker", "other"}, {"discover", "--tracker", "local", "--tracker", "none"}, {"diagnose", "--apply"}} {
		var out, diag bytes.Buffer
		if runTask(args, &out, &diag) == 0 || out.Len() != 0 || diag.Len() == 0 {
			t.Fatal(args, out.String(), diag.String())
		}
	}
}

func TestBoardInspectionEvidence(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKCHAIN_TRACKER", "local")
	t.Setenv("TASKS_DIR", "work")
	files := map[string]string{
		"blocked/001-a.md":       "---\nid: TASK-001\norigin-key: cause/a\ndepends-on: [TASK-2, TASK-99]\n---\n## Completion Criteria\n- [x] Built\n- [ ] Inspect | verify: human — owner\n",
		"_archive/done/002-b.md": "---\nid: TASK-002\norigin-key: cause/a\n---\n",
		"todo/003-c.md":          "---\nid: TASK-003\nagent: human\nexec-tier: strong\n---\n",
		"doing/004-d.md":         "---\nid: TASK-004\n---\n## Completion Criteria\n- [x] First\n- [ ] One | verify: `touch executed`\n- [ ] Two | verify: `touch executed`\n",
		"todo/005-f.md":          "---\nid: TASK-005\nexec-tier: ' Human '\nneeds-human: false\n---\n## Completion Criteria\n- [ ] Inspect | verify: human — owner\n",
		"todo/006-g.md":          "---\nid: TASK-006\nneeds-human: true\n---\n",
		"review/004-e.md":        "---\nid: TASK-4\n---\n",
	}
	for name, body := range files {
		path := filepath.Join("work", name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := inspectCLI(t, "discover")
	if len(d.Cards) != len(files) || len(d.Findings) != 0 || d.Board != "work" {
		t.Fatal(d)
	}
	for _, c := range d.Cards {
		want := c.ID == "TASK-003" || c.ID == "TASK-005" || c.ID == "TASK-006"
		if c.Human != want {
			t.Fatalf("human assignment: %+v", c)
		}
	}
	r := inspectCLI(t, "diagnose")
	counts := map[string]int{}
	for _, f := range r.Findings {
		counts[f.Code]++
		if f.Evidence == "" || f.Next == "" || f.Path == "" || strings.Contains(f.Evidence, "touch") {
			t.Fatal(f)
		}
	}
	for code, want := range map[string]int{"completed-dependency": 1, "dependency-not-seen": 1, "human-verification-only": 1, "partial-criteria": 1, "repeated-check": 1, "duplicate-id": 2, "duplicate-origin": 2, "human-execution-tier": 1} {
		if counts[code] != want {
			t.Fatalf("%s: %+v", code, r)
		}
	}
	if err := filepath.WalkDir(".", func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if path != "." && path != "work" && !strings.HasPrefix(path, "work/") {
				t.Fatal(path)
			}
			return nil
		}
		raw, err := os.ReadFile(path)
		body, ok := files[strings.TrimPrefix(filepath.ToSlash(path), "work/")]
		if err != nil || !ok || string(raw) != body {
			t.Fatalf("unexpected change %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBoardInspectionTypedHumanMetadata(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_TRACKER", "local")
	writeCardFile(t, "tasks/todo/001-quoted.md", "---\nid: TASK-1\nneeds-human: \"true\"\n---\n")
	writeCardFile(t, "tasks/todo/002-merged.md", "---\nid: TASK-2\n<<: {needs-human: true}\n---\n")
	writeCardFile(t, "tasks/todo/003-false.md", "---\nid: TASK-3\nneeds-human: false\n---\n")
	for _, mode := range []string{"discover", "diagnose"} {
		r := inspectCLI(t, mode)
		if len(r.Cards) != 3 || r.Cards[0].Human || !r.Cards[1].Human || r.Cards[2].Human {
			t.Fatalf("%s: %+v", mode, r.Cards)
		}
		if mode == "diagnose" && (len(r.Findings) != 1 || r.Findings[0].Code != "invalid-frontmatter" || r.Findings[0].Path != r.Cards[0].Path) {
			t.Fatal(r.Findings)
		}
	}
}

func TestBoardInspectionCollisionsWithInvalidRouting(t *testing.T) {
	for _, tc := range []struct {
		name, second string
		invalid      int
	}{
		{"mixed", "false", 1},
		{"both invalid", `"false"`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("TASKS_DIR", "tasks")
			t.Setenv("TASKCHAIN_TRACKER", "local")
			const first = "tasks/todo/001-a.md"
			const second = "tasks/todo/001-b.md"
			writeCardFile(t, first, "---\nid: TASK-001\norigin-key: shared\nneeds-human: \"true\"\ndepends-on: [TASK-99]\n---\n")
			writeCardFile(t, second, "---\nid: TASK-1\norigin-key: shared\nneeds-human: "+tc.second+"\n---\n")
			r := inspectCLI(t, "diagnose")
			counts := map[string]int{}
			for _, f := range r.Findings {
				counts[f.Path+":"+f.Code]++
			}
			for _, path := range []string{first, second} {
				if counts[path+":duplicate-id"] != 1 || counts[path+":duplicate-origin"] != 1 {
					t.Fatalf("missing collision for %s: %+v", path, r.Findings)
				}
			}
			if len(r.Findings) != 4+tc.invalid || counts[first+":invalid-frontmatter"] != 1 || counts[second+":invalid-frontmatter"] != tc.invalid-1 {
				t.Fatalf("unexpected routing diagnostics: %+v", r.Findings)
			}
		})
	}
}

func TestBoardInspectionBrokenMappingDoesNotSupplyIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_TRACKER", "local")
	writeCardFile(t, "tasks/todo/001-a.md", "---\nid: TASK-1\norigin-key: shared\n---\n")
	writeCardFile(t, "tasks/todo/001-b.md", "---\nid: TASK-1\norigin-key: shared\nneeds-human: [\n---\n")
	r := inspectCLI(t, "diagnose")
	if len(r.Findings) != 1 || r.Findings[0].Code != "invalid-frontmatter" {
		t.Fatal(r.Findings)
	}
}

func TestBoardInspectionHelpExplainsUnscannedCoverage(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKCHAIN_TRACKER", "local")
	t.Setenv("TASKS_DIR", "/invalid")
	for _, mode := range []string{"discover", "diagnose"} {
		for _, flag := range []string{"--help", "-h"} {
			var out, diag bytes.Buffer
			if code := runTask([]string{mode, flag}, &out, &diag); code != 0 || diag.Len() != 0 {
				t.Fatalf("%s %s: exit %d: %s", mode, flag, code, diag.String())
			}
			for _, want := range []string{
				"task " + mode, "Read-only", "--tracker, then TASKCHAIN_TRACKER, then unknown",
				"top-level names only", "Only local reads cards", "archived cards",
				"coverage=not-scanned", "no board count",
			} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("%s %s: missing %q in %q", mode, flag, want, out.String())
				}
			}
			if strings.Contains(out.String(), "missing dependency") != (mode == "diagnose") {
				t.Errorf("%s %s: unexpected diagnostic guidance in %q", mode, flag, out.String())
			}
		}
	}
}
