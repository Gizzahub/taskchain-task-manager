package main

import (
	"strings"
	"testing"
)

func TestBoardInspectionListFilterGuidance(t *testing.T) {
	t.Setenv("TASKS_DIR", "tasks")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "todo status",
			args: []string{"list", "--status", "todo"},
			want: []string{"unknown --status value: todo", "--status pending", "--category todo"},
		},
		{
			name: "limit with JSON",
			args: []string{"list", "--json", "--limit", "5"},
			want: []string{"unknown flag: --limit", "task list --summary", "all matching cards", "task recommend --limit N", "ranked recommendations"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runTaskOut(t, tc.args...)
			if code != 1 || stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			for _, fragment := range tc.want {
				if !strings.Contains(stderr, fragment) {
					t.Errorf("stderr=%q want %q", stderr, fragment)
				}
			}
		})
	}
}
