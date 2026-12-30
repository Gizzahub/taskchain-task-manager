package taskflow

import (
	"testing"
	"time"
)

func TestWorkViewDirectPrerequisiteDetail(t *testing.T) {
	const route = "; follow the card's assigned route"
	blocked := ParseCard("blocked/002-first.md", []byte("---\nid: TASK-2\nblocked-reason: private context\n---\n"))
	external := ParseCard("todo/003-second.md", []byte("---\nid: TASK-3\nexecution-mode: external\nneeds-human: true\n---\n"))
	done := ParseCard("done/004-done.md", []byte("---\nid: TASK-4\n---\n"))
	waiting := ParseCard("todo/005-waiting.md", []byte("---\nid: TASK-5\ndepends-on: TASK-2\nneeds-human: true\n---\n"))
	checks := ParseCard("todo/006-checks.md", []byte("---\nid: TASK-6\n---\n\n## Completion Criteria\n\n- [ ] Verify | verify: human — owner\n"))
	for _, tc := range []struct {
		name, deps, subject, detail string
		extra                       *Card
	}{
		{"blocked", "TASK-2", "TASK-2", "TASK-2 is blocked", nil},
		{"external", "TASK-3", "TASK-3", "TASK-3: external action required" + route, nil},
		{"one remaining", "[TASK-4, TASK-2]", "TASK-2", "TASK-2 is blocked", nil},
		{"multiple", "[TASK-2, TASK-3]", "TASK-2, TASK-3", "", nil},
		{"waiting", "TASK-5", "TASK-5", "", nil},
		{"human criterion", "TASK-6", "TASK-6", "", nil},
		{"padded reference", "TASK-002", "TASK-002", "", nil},
		{"filename", "002-first", "002-first", "", nil},
		{"duplicate", "TASK-2", "TASK-2", "", ParseCard("todo/other.md", []byte("---\nid: TASK-2\n---\n"))},
		{"padded collision", "TASK-2", "TASK-2", "", ParseCard("todo/other.md", []byte("---\nid: TASK-002\n---\n"))},
		{"prefix collision", "TASK-2", "TASK-2", "", ParseCard("todo/other.md", []byte("---\nid: TASK-2-extra\n---\n"))},
		{"filename collision", "TASK-2", "TASK-2", "", ParseCard("todo/TASK-2-other.md", nil)},
		{"repeated extension collision", "TASK-2", "TASK-2", "", ParseCard("todo/TASK-2.md.md", nil)},
		{"decision", "TASK-7", "TASK-7", "TASK-7: decision required" + route, ParseCard("todo/007.md", []byte("---\nid: TASK-7\nexecution-mode: decision\n---\n"))},
		{"human", "TASK-7", "TASK-7", "TASK-7: human assignment" + route, ParseCard("todo/007.md", []byte("---\nid: TASK-7\nagent: human\n---\n"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child := ParseCard("todo/001-next.md", []byte("---\nid: TASK-1\ndepends-on: "+tc.deps+"\n---\n"))
			cards := []*Card{child, blocked, external, done, waiting, checks}
			if tc.extra != nil {
				cards = append(cards, tc.extra)
			}
			for _, reverse := range []bool{false, true} {
				if reverse {
					cards = append(cards[1:], child)
				}
				rows, err := projectWork(cards, nil, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				row := rows[0]
				if reverse {
					row = rows[len(rows)-1]
				}
				if row.ID != child.ID || row.Phase != "todo" || row.State != "waiting" || row.Reason != "dependency" || row.Subject != tc.subject || row.Detail != tc.detail {
					t.Fatalf("unexpected waiting row: %+v", row)
				}
				checkWorkDetailRendering(t, []Work{row}, tc.detail)
			}
		})
	}
}

func TestWorkViewUnresolvedPrerequisiteDetail(t *testing.T) {
	blocked := ParseCard("blocked/002-first.md", []byte("---\nid: TASK-2\n---\n"))
	for _, deps := range []string{"[TASK-2, TASK-99]", "task-2"} {
		child := ParseCard("todo/001-next.md", []byte("---\nid: TASK-1\ndepends-on: "+deps+"\n---\n"))
		rows, err := projectWork([]*Card{child, blocked}, nil, time.Now())
		if err != nil || len(rows) != 2 || rows[0].State != "unknown" || rows[0].Detail != "unresolved dependency" {
			t.Fatalf("deps %q: rows = %+v, err = %v", deps, rows, err)
		}
	}
}
