package taskflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreflightCriteriaAfterInlineDelimiters(t *testing.T) {
	const criteria = "\n\n## Completion Criteria\n- [ ] visible | verify: `test -f result`\n"
	for _, summary := range []string{"plain", "`cmd` example", "``a`b`` example", "~draft", "~~removed~~"} {
		body := "## Summary\n" + summary + criteria
		card := ParseCard("todo/001-example.md", []byte(body))
		got := preflightCheckCard(card, "todo", 0)
		if got.Criteria != 1 || got.Bound != 1 || len(got.Blocking) != 0 {
			t.Errorf("summary %q: %+v", summary, got)
		}
	}
}

func TestCriteriaInsideCodeFences(t *testing.T) {
	const hidden = "## Completion Criteria\n- [ ] hidden\n"
	const visible = "## Completion Criteria\n- [ ] visible | verify: `test -f result`\n"
	for _, tc := range []struct {
		open, close string
		want        int
	}{
		{"```md", "```", 1},
		{"~~~", "~~~~", 1},
		{"````", "```", 0},
		{"~~~", "```", 0},
		{"```", "``` more", 0},
		{"~~~", "", 0},
	} {
		body := tc.open + "\n" + hidden + tc.close + "\n" + visible
		got := preflightCheckCard(ParseCard("todo/001-example.md", []byte(body)), "todo", 0)
		if got.Criteria != tc.want || got.Bound != tc.want {
			t.Errorf("open %q close %q: %+v", tc.open, tc.close, got)
		}
	}
}

func TestMoveCardPreservesInlineExamples(t *testing.T) {
	const example = "`| **Status** | example | [ref](notes.md)`"
	const inbound = "``[예시](001-mover.md) `text` ``"
	const source = "tasks/todo/001-mover.md"
	const other = "tasks/todo/002-linker.md"
	if got, synced := replaceFirstStatusCellOutsideFences(example, StatusInProgress); synced || got != example {
		t.Fatalf("example rewritten: %q, synced=%v", got, synced)
	}
	root := initBoardForTest(t, map[string]string{
		source: moverCard + example + " [real](notes.md)\n| **Status** | Todo |\n",
		other:  "---\nid: TASK-002\n---\n" + inbound + " [real](001-mover.md)\n",
	})
	_, synced, _, err := MoveCard(root, source, MoveDestination{Zone: "doing", Status: StatusInProgress})
	if err != nil || !synced {
		t.Fatalf("move: %v, synced=%v", err, synced)
	}
	for rel, want := range map[string]string{
		"tasks/doing/001-mover.md": example + " [real](../todo/notes.md)\n| **Status** | " + StatusInProgress.StatusCell() + " |\n",
		other:                      inbound + " [real](../doing/001-mover.md)\n",
	} {
		got, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil || !strings.HasSuffix(string(got), want) {
			t.Errorf("%s: got %q, want suffix %q, err=%v", rel, got, want, err)
		}
	}
}
