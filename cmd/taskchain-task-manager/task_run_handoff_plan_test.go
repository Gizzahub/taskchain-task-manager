package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunHandoffPlanUsage(t *testing.T) {
	t.Setenv("TASKS_DIR", "")
	var out, stderr bytes.Buffer
	if code := runTask([]string{"run-handoff-plan", "--help"}, &out, &stderr); code != 0 || !strings.Contains(out.String(), runHandoffPlanUsage) || stderr.Len() != 0 {
		t.Fatalf("help code=%d stdout=%q stderr=%q", code, &out, &stderr)
	}
	out.Reset()
	stderr.Reset()
	if code := runTask([]string{"run-handoff-plan", "--task", "sample-task"}, &out, &stderr); code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), runHandoffPlanUsage) {
		t.Fatalf("missing flags code=%d stdout=%q stderr=%q", code, &out, &stderr)
	}
}
