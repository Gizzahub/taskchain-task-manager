package taskflow

import "testing"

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
