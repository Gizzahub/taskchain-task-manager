package main

import (
	"strings"
	"testing"
)

func TestCriterionBindUsage(t *testing.T) {
	t.Setenv("TASKS_DIR", "")
	t.Chdir(t.TempDir())
	code, stdout, stderr := runTaskOut(t, "criterion-bind")
	if code != 2 || !strings.Contains(stderr, criterionBindUsage) || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runTaskOut(t, "criterion-bind", "--help")
	if code != 0 || !strings.Contains(stdout, criterionBindUsage) || stderr != "" {
		t.Fatalf("help code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
