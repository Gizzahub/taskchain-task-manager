package main

import (
	"strings"
	"testing"
)

func TestTodoHelpExplainsHandoffEligibility(t *testing.T) {
	var out strings.Builder
	if err := taskStateCommand(t.Context(), "todo-run", []string{"--help"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []string{"Read-only", "implementation", "completed dependencies", "human and external", "Archived completions", "rejects the entire request"} {
		if !strings.Contains(out.String(), phrase) {
			t.Errorf("todo-run help missing %q: %s", phrase, out.String())
		}
	}
	if strings.Contains(stateHelp("review-run"), "completed dependencies") {
		t.Error("todo selection rules leaked into review help")
	}
}
