package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTaskReportRoute(t *testing.T) {
	const missing = "UNDECLARED\nnext: report that ce-tasks.yaml declares no issue-reporting; do not guess a route\n"
	const board = "taskchain-task-manager task new issue"
	const github = "https://github.example.org/group/project"
	const gitlab = "https://gitlab.example.org:8443/group/sub/project"
	for _, tc := range []struct {
		name, config, text              string
		route, tracker, confirm, writer any
	}{
		{"missing", "", missing, nil, nil, nil, nil},
		{"unrelated", "task-gate: {}\n", missing, nil, nil, nil, nil},
		{"board", "issue-reporting: {schema-version: 1, route: board}\n", "DECLARED route=board\nwriter: " + board + "\n", "board", nil, nil, board},
		{"none", "issue-reporting: {schema-version: 1, route: none}\n", "DECLARED route=none\nnext: report findings to the user; this repository declares no tracker\n", "none", nil, nil, nil},
		{"github", "issue-reporting: {schema-version: 1, route: github, tracker: " + github + "}\n", "DECLARED route=github\ntracker: " + github + "\nexternal-write: confirm\n", "github", github, "confirm", nil},
		{"gitlab", "issue-reporting: {schema-version: 1, route: gitlab, tracker: " + gitlab + "}\n", "DECLARED route=gitlab\ntracker: " + gitlab + "\nexternal-write: confirm\n", "gitlab", gitlab, "confirm", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("TASKS_DIR", "/invalid")
			if tc.config != "" {
				if err := os.WriteFile("ce-tasks.yaml", []byte(tc.config), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errOut bytes.Buffer
			if code := taskReportRoute(nil, &out, &errOut); code != 0 || out.String() != tc.text || errOut.Len() != 0 {
				t.Fatalf("text: exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
			}
			out.Reset()
			if code := runTask([]string{"report-route", "--json"}, &out, &errOut); code != 0 || errOut.Len() != 0 {
				t.Fatalf("json: exit %d, stderr %q", code, errOut.String())
			}
			status := "declared"
			if tc.route == nil {
				status = "undeclared"
			}
			want := map[string]any{"status": status, "route": tc.route, "tracker": tc.tracker, "externalWrite": tc.confirm, "writer": tc.writer}
			var got map[string]any
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("json: got %s, want %v, error %v", out.String(), want, err)
			}
			entries, err := os.ReadDir(".")
			if err != nil {
				t.Fatal(err)
			}
			if tc.config == "" && len(entries) != 0 || tc.config != "" && len(entries) != 1 {
				t.Fatalf("unexpected files: %v", entries)
			}
			if tc.config != "" {
				raw, err := os.ReadFile("ce-tasks.yaml")
				if err != nil || string(raw) != tc.config {
					t.Fatalf("configuration changed: %q, %v", raw, err)
				}
			}
		})
	}
}

func TestTaskReportRouteInvalidDeclaration(t *testing.T) {
	for _, block := range []string{
		"[", "null", "board", "[board]", "{}",
		`{schema-version: "1", route: board}`,
		"{schema-version: 1.0, route: board}",
		"{schema-version: 2, route: board}",
		"{route: board}",
		"{schema-version: 1, route: jira}",
		"{schema-version: 1, route: board, route: none}",
		"{schema-version: 1, route: none, tracker: null}",
		`{schema-version: 1, route: board, tracker: ""}`,
		"{schema-version: 1, route: board, external-write: confirm}",
		"{schema-version: 1, route: github}",
		"{schema-version: 1, route: gitlab, tracker: https://example.org/project}",
		"{schema-version: 1, route: github, tracker: https://example.org/group/sub/project}",
	} {
		t.Run(block, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile("ce-tasks.yaml", []byte("issue-reporting: "+block+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			checkReportRouteError(t, 1, nil)
			checkReportRouteError(t, 1, []string{"--json"})
		})
	}
}

func TestTaskReportRouteArgsAndReadErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("ce-tasks.yaml", 0700); err != nil {
		t.Fatal(err)
	}
	checkReportRouteError(t, 1, nil)
	for _, args := range [][]string{{"extra"}, {"--help", "--json"}, {"--bad", "-h"}} {
		checkReportRouteError(t, 2, args)
	}
	for _, flag := range []string{"--help", "-h"} {
		var out, errOut bytes.Buffer
		if code := taskReportRoute([]string{flag}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "Usage:") || errOut.Len() != 0 {
			t.Fatalf("help: exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
		}
	}
}

func checkReportRouteError(t *testing.T, want int, args []string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := taskReportRoute(args, &out, &errOut); code != want || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "Error: ") {
		t.Fatalf("exit %d, want %d, stdout %q, stderr %q", code, want, out.String(), errOut.String())
	}
}

func TestReportTrackerValidation(t *testing.T) {
	for _, tracker := range []string{
		"group/repo", "https:///group/repo", "https://host:/group/repo", "https://host:0/group/repo",
		"https://host:99999/group/repo", "https://host:0443/group/repo", "https://host/group//repo",
		"https://host/group/..", "https://host/%2e/repo", "https://host/group/repo%20",
		"https://host/group/repo%2F", "https://host/group/repo%2Egit", "https://host/group/repo.git.git",
		"https://host/group/my repo", "https://host/repo.git",
	} {
		if err := validateReportTracker("github", tracker); err == nil || strings.Contains(err.Error(), "did you mean") {
			t.Errorf("tracker %q: expected refusal without a hint, got %v", tracker, err)
		}
	}
	for _, tracker := range []string{
		"http://host/group/repo/", "git@host:group/repo.git", "ssh://git@host:2222/group/repo.git",
		"https://host/group/repo#readme", "https://host/group/repo?tab=issues", "https://me@host/group/repo",
		" https://host/group/repo", "https://host/group/repo.git",
	} {
		if err := validateReportTracker("github", tracker); err == nil || !strings.HasSuffix(err.Error(), "did you mean: tracker: https://host/group/repo") {
			t.Errorf("tracker %q: expected canonical hint, got %v", tracker, err)
		}
	}
}
