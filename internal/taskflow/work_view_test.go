package taskflow

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestWorkViewConditions(t *testing.T) {
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_WORK_REPOSITORY", "demo")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c := ParseCard("doing/001-a.md", []byte("---\nid: TASK-001\ntitle: first\n---\n"))
	key := workKey{Source: "build", Run: "17", Attempt: 2, Candidate: "head-a", Target: "base-b"}
	wait := workWait{Card: c.ID, Path: c.RepoRel(), Digest: fmt.Sprintf("%x", sha256.Sum256(c.Raw)), Reason: "ci", Owner: "owner", Condition: "tests passed", Next: "review", Key: key}
	for _, tt := range []struct {
		name, want string
		change     func(*workWait)
	}{
		{"current", "ready-to-resume", func(w *workWait) {}},
		{"pending", "waiting", func(w *workWait) { w.Observation.Result = "pending" }},
		{"failure", "blocked", func(w *workWait) { w.Observation.Result = "failed" }},
		{"unavailable", "unknown", func(w *workWait) { w.Observation = nil }},
		{"earlier retry", "unknown", func(w *workWait) { w.Observation.Key.Attempt-- }},
		{"other run", "unknown", func(w *workWait) { w.Key.Run = "18" }},
		{"other source", "unknown", func(w *workWait) { w.Key.Source = "elsewhere" }},
		{"changed base", "unknown", func(w *workWait) { w.Key.Target = "base-c" }},
		{"changed head", "unknown", func(w *workWait) { w.Key.Candidate = "head-b" }},
		{"edited", "unknown", func(w *workWait) { w.Digest = "old" }},
		{"moved", "unknown", func(w *workWait) { w.Path = "tasks/doing/moved.md" }},
		{"expired", "unknown", func(w *workWait) { w.Observation.Expires = now }},
		{"future", "unknown", func(w *workWait) { w.Observation.Observed = now.Add(time.Second) }},
		{"unrecognized", "unknown", func(w *workWait) { w.Observation.Result = "maybe" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			w := wait
			w.Observation = &workObservation{Key: key, Result: "satisfied", Observed: now, Expires: now.Add(time.Hour)}
			tt.change(&w)
			data, err := yaml.Marshal(workSnapshot{Version: 1, Repository: "demo", Waits: []workWait{w}})
			if err != nil {
				t.Fatal(err)
			}
			if err = writeFileForTest(root, "tasks/.ce/work-view.yaml", data); err != nil {
				t.Fatal(err)
			}
			rows, err := WorkView(root, []*Card{ParseCard("todo/003-b.md", nil), c}, now)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "ready-to-resume" && rows[0].ID != c.ID {
				t.Fatal("resumable work did not lead")
			}
			if rows[0].ID != c.ID {
				rows = rows[1:]
			}
			if rows[0].State != tt.want {
				t.Fatalf("got %+v", rows[0])
			}
			if tt.name == "failure" && rows[0].Detail != "" {
				t.Fatalf("unexpected blocker detail for a failed observation: %+v", rows[0])
			}
			// Neither a current success nor an old observation can undo a manual stop.
			for _, zone := range []string{"suspended", "blocked"} {
				paused := ParseCard(filepath.ToSlash(filepath.Join(zone, "001-a.md")), c.Raw)
				rows, err := WorkView(root, []*Card{paused}, now)
				if err != nil || rows[0].State != zone {
					t.Fatalf("%s: %+v %v", zone, rows, err)
				}
			}
		})
	}
}

func TestWorkViewBlockedFields(t *testing.T) {
	for _, tc := range []struct {
		name, metadata, reason, condition, detail string
	}{
		{"missing", "", "", "", "missing blocker fields: blocked-reason, unblock-condition"},
		{"blank reason", "blocked-reason: '  '\nunblock-condition: tests pass\n", "", "tests pass", "missing blocker fields: blocked-reason"},
		{"blank condition", "blocked-reason: failed\nunblock-condition: '  '\n", "failed", "", "missing blocker fields: unblock-condition"},
		{"complete", "blocked-reason: failed\nunblock-condition: tests pass\n", "failed", "tests pass", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "---\nid: TASK-001\ntitle: example\nowner: reviewer\n" + tc.metadata + "---\n"
			card := ParseCard("blocked/001-a.md", []byte(raw))
			rows, err := WorkView(t.TempDir(), []*Card{card}, time.Now())
			if err != nil || len(rows) != 1 {
				t.Fatalf("rows = %+v, err = %v", rows, err)
			}
			row := rows[0]
			if row.Phase != "blocked" || row.State != "blocked" || row.Owner != "reviewer" ||
				strings.TrimSpace(row.Reason) != tc.reason || strings.TrimSpace(row.Condition) != tc.condition || row.Detail != tc.detail {
				t.Fatalf("unexpected blocked row: %+v", row)
			}

			var output strings.Builder
			if err := RenderWork(&output, rows, false); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(output.String(), "  detail: "); got != (tc.detail != "") ||
				(tc.detail != "" && !strings.Contains(output.String(), "  detail: "+tc.detail+"\n")) {
				t.Fatalf("unexpected text: %q", output.String())
			}
			output.Reset()
			if err := RenderWork(&output, rows, true); err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Work []map[string]string
			}
			if err := json.Unmarshal([]byte(output.String()), &decoded); err != nil || len(decoded.Work) != 1 {
				t.Fatalf("JSON = %q, err = %v", output.String(), err)
			}
			detail, present := decoded.Work[0]["detail"]
			if detail != tc.detail || present != (tc.detail != "") {
				t.Fatalf("unexpected JSON: %q", output.String())
			}
		})
	}
}

func TestWorkViewInvalidSnapshot(t *testing.T) {
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_WORK_REPOSITORY", "demo")
	for _, raw := range []string{"", "version: 2\nrepository: demo\nwaits: []", "version: 1\nrepository: other\nwaits: []", "version: 1\nrepository: demo\nwaits: []\n---\n{}", "version: 1\nrepository: demo\nwaits: []\nextra: yes", "version: 1\nrepository: demo\nwaits: [{}]"} {
		root := t.TempDir()
		if err := writeFileForTest(root, "tasks/.ce/work-view.yaml", []byte(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err := WorkView(root, nil, time.Now()); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	root := t.TempDir()
	entry := "  - {card: TASK-001, path: x, digest: x, owner: owner, condition: pass, next: review, reason: ci, key: {source: a, run: b, attempt: 1, candidate: c, target: d}}\n"
	if err := writeFileForTest(root, "tasks/.ce/work-view.yaml", []byte("version: 1\nrepository: demo\nwaits:\n"+entry+entry)); err != nil {
		t.Fatal(err)
	}
	if _, err := WorkView(root, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "duplicate wait") {
		t.Fatalf("duplicate error = %v", err)
	}
}

func TestWorkViewMalformedDependencyCannotResume(t *testing.T) {
	c := ParseCard("doing/001-a.md", []byte("---\nid: TASK-001\ndepends-on: {broken: true}\n---\n"))
	r := workRow(c, buildCompletionIndex([]*Card{c}), workWait{Card: c.ID}, time.Now())
	if r.State != "unknown" || r.Detail != "invalid card or dependencies" {
		t.Fatal(r)
	}
}

func TestWorkViewScalarDependencyAndClosedWait(t *testing.T) {
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_WORK_REPOSITORY", "demo")
	root := t.TempDir()
	now := time.Now().UTC()
	c := ParseCard("doing/001-a.md", []byte("---\nid: TASK-001\ndepends-on: TASK-002\ndependencies: null\n---\n"))
	key := workKey{"build", "run", 1, "candidate", "base"}
	w := workWait{Card: c.ID, Path: c.RepoRel(), Digest: fmt.Sprintf("%x", sha256.Sum256(c.Raw)), Reason: "ci", Owner: "owner", Condition: "pass", Next: "review", Key: key,
		Observation: &workObservation{key, "satisfied", now, now.Add(time.Minute)}}
	raw, err := yaml.Marshal(workSnapshot{Version: 1, Repository: "demo", Waits: []workWait{w}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileForTest(root, "tasks/.ce/work-view.yaml", raw); err != nil {
		t.Fatal(err)
	}
	pred := ParseCard("done/002-b.md", []byte("---\nid: TASK-002\n---\n"))
	if rows, err := WorkView(root, []*Card{c, pred}, now); err != nil || len(rows) != 1 || rows[0].State != "ready-to-resume" {
		t.Fatalf("scalar: %+v %v", rows, err)
	}
	for _, zone := range []string{"done", "_archive/done"} {
		closed := ParseCard(zone+"/001-a.md", c.Raw)
		if rows, err := WorkView(root, []*Card{closed, pred}, now); err != nil || len(rows) != 0 {
			t.Fatalf("closed: %+v %v", rows, err)
		}
	}
	if _, err := WorkView(root, []*Card{pred}, now); err == nil {
		t.Fatal("orphan wait was hidden")
	}
}

func TestWorkViewReadLimit(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TASKS_DIR", "tasks")
	const name = "tasks/.ce/work-view.yaml"
	if err := writeFileForTest(root, name, []byte(strings.Repeat("x", 1<<20+1))); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWorkWaits(root); err == nil || !strings.Contains(err.Error(), "read limit") {
		t.Fatalf("over limit: %v", err)
	}
	if data, err := readContainedRegularLimit(root, filepath.Join(root, name), 1<<20+1); err != nil || len(data) != 1<<20+1 {
		t.Fatalf("exact limit: %d %v", len(data), err)
	}
}

func TestWorkViewMissingID(t *testing.T) {
	rows := []Work{{State: "todo", ID: "TASK-001", Title: "first", Path: "a.md"}, {State: "todo", Title: "rollout", Path: "b.md"}}
	var out strings.Builder
	if err := RenderWork(&out, rows, false); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Work (2) [1 without ID]\n[todo] TASK-001 first (a.md)\n[todo] (no ID) rollout (b.md)\n" {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := RenderWork(&out, rows, true); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Work []Work `json:"work"`
	}
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil || len(result.Work) != 2 || result.Work[1].ID != "" || result.Work[1].Path != "b.md" {
		t.Fatal(err, out.String())
	}
}
