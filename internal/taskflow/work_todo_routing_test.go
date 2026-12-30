package taskflow

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWorkViewTodoRouting(t *testing.T) {
	const (
		hold    = "human or non-implementation action; follow the card's assigned route"
		human   = "- [ ] Review evidence | verify: human — owner\n"
		auto    = "- [ ] Check output | verify: `make check`\n"
		checked = "- [x] Review evidence | verify: human — owner\n"
		one     = "outstanding human checks: 1"
	)
	for _, tc := range []struct {
		name, metadata, criteria, want string
	}{
		{"ordinary", "", auto, ""},
		{"unbound", "", "- [ ] Inspect output\n", ""},
		{"human", "needs-human: true\n", auto, hold},
		{"legacy human", "agent: human\n", "", hold},
		{"external", "execution-mode: external\nneeds-human: true\n", human, hold},
		{"decision", "execution-mode: decision\nneeds-human: true\n", "", hold},
		{"only human checks", "", human, one},
		{"multiple human checks", "", human + human, "outstanding human checks: 2"},
		{"partial", "", checked + human, one},
		{"mixed", "", human + auto, ""},
		{"closed", "", checked, ""},
		{"invalid metadata", "needs-human: \"false\"\n", human, ""},
		{"invalid mode", "execution-mode: unknown\n", human, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "---\nid: TASK-1\ntitle: Example\n" + tc.metadata + "---\n\n## Completion Criteria\n\n" + tc.criteria
			c := ParseCard("todo/001-example.md", []byte(raw))
			rows, err := WorkView(t.TempDir(), []*Card{c}, time.Now())
			if err != nil || len(rows) != 1 || rows[0].State != "todo" || rows[0].Phase != "todo" || rows[0].Detail != tc.want {
				t.Fatalf("work rows = %+v, err = %v", rows, err)
			}
			checkWorkDetailRendering(t, rows, tc.want)
		})
	}
}

func TestWorkViewReviewHumanChecks(t *testing.T) {
	const (
		human   = "- [ ] Review evidence | verify: human — owner\n"
		auto    = "- [ ] Check output | verify: `make check`\n"
		checked = "- [x] Review evidence | verify: human — owner\n"
		one     = "outstanding human checks: 1"
	)
	for _, tc := range []struct {
		name, metadata, criteria, want string
	}{
		{"only human checks", "", human, one},
		{"manual routing", "needs-human: true\n", human + human, "outstanding human checks: 2"},
		{"partial", "", checked + human, one},
		{"mixed", "", human + auto, ""},
		{"closed", "", checked, ""},
		{"no criteria", "needs-human: true\n", "", ""},
		{"invalid metadata", "execution-mode: unknown\n", human, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "---\nid: TASK-1\ntitle: Example\n" + tc.metadata + "---\n\n## Completion Criteria\n\n" + tc.criteria
			c := ParseCard("review/001-example.md", []byte(raw))
			rows, err := WorkView(t.TempDir(), []*Card{c}, time.Now())
			if err != nil || len(rows) != 1 || rows[0].State != "review" || rows[0].Phase != "review" || rows[0].Detail != tc.want {
				t.Fatalf("work rows = %+v, err = %v", rows, err)
			}
			checkWorkDetailRendering(t, rows, tc.want)
		})
	}
}

func checkWorkDetailRendering(t *testing.T, rows []Work, want string) {
	t.Helper()
	for _, asJSON := range []bool{false, true} {
		var output bytes.Buffer
		if err := RenderWork(&output, rows, asJSON); err != nil {
			t.Fatal(err)
		}
		if want != "" && !strings.Contains(output.String(), want) {
			t.Fatalf("missing detail in %q", output.String())
		}
	}
}

func TestWorkViewReviewPreservesWaitDetail(t *testing.T) {
	c := ParseCard("review/001-example.md", []byte("---\nid: TASK-1\n---\n\n## Completion Criteria\n\n- [ ] Review evidence | verify: human — owner\n"))
	rows, err := projectWork([]*Card{c}, map[string]workWait{c.ID: {Card: c.ID, Path: c.RepoRel(), Digest: "old"}}, time.Now())
	if err != nil || len(rows) != 1 || rows[0].State != "unknown" || rows[0].Detail != "card changed" {
		t.Fatalf("work rows = %+v, err = %v", rows, err)
	}
}

func TestWorkViewTodoPreservesDependencyAndWaitDetails(t *testing.T) {
	held := ParseCard("todo/001-held.md", []byte("---\nid: TASK-1\nneeds-human: true\ndepends-on: [TASK-2]\n---\n"))
	other := ParseCard("todo/002-other.md", []byte("---\nid: TASK-2\nneeds-human: true\n---\n"))
	empty := ParseCard("todo/003-empty.md", nil)
	rows, err := projectWork([]*Card{held, other, empty}, map[string]workWait{other.ID: {Card: other.ID}}, time.Now())
	if err != nil || len(rows) != 3 {
		t.Fatalf("work rows = %+v, err = %v", rows, err)
	}
	if rows[0].State != "waiting" || rows[0].Reason != "dependency" || rows[0].Subject != other.ID || rows[0].Detail != "" {
		t.Fatal(rows[0])
	}
	if rows[1].State != "unknown" || rows[1].Detail != "wait outside doing or review" {
		t.Fatal(rows[1])
	}
	if rows[2].State != "todo" || rows[2].Detail != "" {
		t.Fatal(rows[2])
	}
}
