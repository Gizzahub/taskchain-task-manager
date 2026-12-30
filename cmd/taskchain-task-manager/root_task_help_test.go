package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRootHelpTaskSynopsis(t *testing.T) {
	for _, arg := range []string{"help", "--help"} {
		var out, diagnostics bytes.Buffer
		if code := run([]string{arg}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
			t.Fatalf("%s: exit %d, stderr %q", arg, code, diagnostics.String())
		}
		want := "       " + strings.TrimPrefix(taskUsage, "usage: ")
		if !strings.HasPrefix(want, "       taskchain-task-manager task <") ||
			strings.Count(out.String(), "\n"+want+"\n") != 1 ||
			strings.Contains(out.String(), "taskchain-task-manager usage:") {
			t.Errorf("%s: invalid task synopsis in %q", arg, out.String())
		}
	}
}
