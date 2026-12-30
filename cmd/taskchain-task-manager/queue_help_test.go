package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestQueueHelpExplainsOutstandingWork(t *testing.T) {
	for _, option := range []string{"--help", "-h"} {
		t.Run(option, func(t *testing.T) {
			var out, diagnostics bytes.Buffer
			code := run([]string{"queue", option}, &out, &diagnostics)
			if code != 0 || out.Len() != 0 {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostics.String())
			}
			for _, want := range []string{
				"-dir", "-json",
				"agentRunnableCount=0 alone cannot establish completion",
				"needsScope", "needsHuman=true",
				"review and waiting work", "task board --work --json",
				"TASKS_DIR", "relative path", "same board as --dir", "required human verification",
			} {
				if !strings.Contains(diagnostics.String(), want) {
					t.Errorf("queue help missing %q: %s", want, diagnostics.String())
				}
			}
		})
	}
}

func TestQueueHelpIsSpecificToQueue(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"ready", "--help"}, &out, &diagnostics); code != 0 ||
		strings.Contains(diagnostics.String(), "agentRunnableCount") {
		t.Fatalf("ready help: code=%d stderr=%q", code, diagnostics.String())
	}
}
