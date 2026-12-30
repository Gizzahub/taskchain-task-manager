package taskflow

import (
	"strings"
	"testing"
)

func TestRenderListSummary(t *testing.T) {
	cards := []*Card{
		{Status: StatusPending, Priority: "Low", Category: "docs"},
		{Status: StatusDone, Priority: "High", Category: "build"},
		{Status: "(unspecified)", Priority: "(unspecified)"},
		{Category: "docs"},
		{},
	}

	for _, tc := range []struct {
		name   string
		asJSON bool
		want   string
	}{
		{
			name: "text",
			want: `=== Task Summary ===
Total: 5 tasks

By Status:
  [ ] (unspecified): 2
  [ ] "(unspecified)": 1
  [x] done: 1
  [ ] pending: 1

By Priority:
  (unspecified): 2
  "(unspecified)": 1
  High: 1
  Low: 1

By Category:
  build: 1
  docs: 2
`,
		},
		{
			name:   "json",
			asJSON: true,
			want: `{
  "total": 5,
  "by_status": {
    "": 2,
    "(unspecified)": 1,
    "done": 1,
    "pending": 1
  },
  "by_priority": {
    "": 2,
    "(unspecified)": 1,
    "High": 1,
    "Low": 1
  },
  "by_category": {
    "build": 1,
    "docs": 2
  }
}
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			if err := RenderListSummary(&out, cards, tc.asJSON); err != nil {
				t.Fatal(err)
			}
			if got := out.String(); got != tc.want {
				t.Fatalf("summary mismatch\ngot:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
