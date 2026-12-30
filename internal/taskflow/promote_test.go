package taskflow

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromoteDryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	writeCards(t, root, "tasks/issue/001-leak.md", issueDoc("ISSUE-1", "Leak", ""))
	before := readTree(t, root)
	result, err := Promote(context.Background(), root, PromoteOptions{Targets: []string{"issue-1"}, DryRun: true, Created: "2026-10-11"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].IssueID != "ISSUE-1" {
		t.Fatalf("candidates=%+v", result.Candidates)
	}
	if readTree(t, root) != before {
		t.Fatal("dry-run changed the tree")
	}
	var text bytes.Buffer
	RenderPromoteText(&text, result)
	if text.String() != "📋 ISSUE-1 would be promoted (tasks/issue/001-leak.md)\n" {
		t.Fatalf("text=%q", text.String())
	}
}

func TestPromoteLinksBothHalvesAndSkipsClosed(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	writeCards(t, root,
		"tasks/issue/001-leak.md", issueDoc("ISSUE-1", "Leak", ""),
		"tasks/issue/002-closed.md", issueDoc("ISSUE-2", "Closed", "resolution: fixed\n"),
		"tasks/todo/009-other.md", cardDoc("TASK-9", "Other", "P2", "S", ""),
	)
	result, err := Promote(context.Background(), root, PromoteOptions{AllOpen: true, Created: "2026-10-11"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Promoted) != 1 || result.Promoted[0].IssueID != "ISSUE-1" || result.Promoted[0].TaskID != "TASK-010" {
		t.Fatalf("promoted=%+v", result.Promoted)
	}
	if len(result.Skipped) != 1 || !strings.Contains(result.Skipped[0].Reason, "resolved as fixed") {
		t.Fatalf("skipped=%+v", result.Skipped)
	}
	issue, err := os.ReadFile(filepath.Join(root, "tasks/issue/001-leak.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(issue), "promoted-to: [TASK-010]\n") || !strings.Contains(string(issue), "## Summary\n\nKeep.\n") {
		t.Fatalf("stamp changed the issue body or missed the link:\n%s", issue)
	}
	task, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(result.Promoted[0].TaskPath)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(task), "- ISSUE-1 — tasks/issue/001-leak.md\n") {
		t.Fatalf("sources missing:\n%s", task)
	}
	_, err = Promote(context.Background(), root, PromoteOptions{Targets: []string{"ISSUE-1"}, Created: "2026-10-11"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(filepath.Join(root, "tasks/issue/001-leak.md"))
	if err != nil || string(again) != string(issue) {
		t.Fatal("a second promote rewrote an existing link")
	}
}

func TestPromoteRefusalsAndRollback(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	writeCards(t, root,
		"tasks/todo/001-task.md", cardDoc("TASK-1", "Not an issue", "P2", "S", ""),
		"tasks/issue/002-open.md", issueDoc("ISSUE-2", "Open", ""),
		"tasks/issue/003-same.md", issueDoc("ISSUE-2", "Same", ""),
		"tasks/issue/004-broken.md", "---\nid: ISSUE-4\ntitle: Broken\n",
	)
	_, err := Promote(context.Background(), root, PromoteOptions{Targets: []string{"TASK-1"}})
	if err == nil || !strings.Contains(err.Error(), "is not under issue/") {
		t.Fatalf("outside: %v", err)
	}
	_, err = Promote(context.Background(), root, PromoteOptions{Targets: []string{"missing"}})
	if err == nil || !strings.Contains(err.Error(), `no card in this corpus answers to "missing"`) {
		t.Fatalf("missing: %v", err)
	}
	_, err = Promote(context.Background(), root, PromoteOptions{Targets: []string{"ISSUE-2"}})
	if err == nil || !strings.Contains(err.Error(), "names 2 cards") {
		t.Fatalf("ambiguous: %v", err)
	}
	_, err = Promote(context.Background(), root, PromoteOptions{Targets: []string{""}})
	if err == nil || !strings.Contains(err.Error(), "empty target") {
		t.Fatalf("empty: %v", err)
	}
	before := countMarkdown(t, root)
	_, err = Promote(context.Background(), root, PromoteOptions{Targets: []string{"tasks/issue/004-broken.md"}, Created: "2026-10-11"})
	if err == nil || !strings.Contains(err.Error(), "no frontmatter") {
		t.Fatalf("unterminated: %v", err)
	}
	if countMarkdown(t, root) != before {
		t.Fatal("a failed stamp left a TASK file behind")
	}
}

func TestPromoteMissingFencePrecedesBatchWrites(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	writeCards(t, root,
		"tasks/issue/001-open.md", issueDoc("ISSUE-1", "Open", ""),
		"tasks/issue/002-broken.md", "---\nid: ISSUE-2\ntitle: Broken\n",
	)
	before := readTree(t, root)
	for _, dry := range []bool{true, false} {
		_, err := Promote(context.Background(), root, PromoteOptions{AllOpen: true, DryRun: dry})
		if err == nil || !strings.Contains(err.Error(), "no frontmatter") || readTree(t, root) != before {
			t.Fatalf("dry=%v: expected structural refusal without writes, got %v", dry, err)
		}
		if _, err := os.Stat(filepath.Join(root, ".git", "ce", "card-id-reservations")); !os.IsNotExist(err) {
			t.Fatalf("dry=%v: unexpected reservation: %v", dry, err)
		}
	}
}

func issueDoc(id, title, extra string) string {
	return "---\nid: " + id + "\ntitle: " + title + "\ntype: bug\n" + extra + "---\n\n## Summary\n\nKeep.\n"
}

func readTree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.Contains(p, string(filepath.Separator)+".git"+string(filepath.Separator)) {
			return nil
		}
		body, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		rel, _ := filepath.Rel(root, p)
		b.WriteString(rel)
		b.Write(body)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func countMarkdown(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(filepath.Join(root, "tasks"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestIntakeRefusesPromotionOutsideImplementation(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	for _, fields := range []string{
		"agent: human\n", "exec-tier: ' Human '\n", "needs-human: true\n",
		"<<: {needs-human: true}\n", "needs-human: \"false\"\n",
		"execution-mode: decision\nneeds-human: true\n", "execution-mode: external\n",
		"execution-mode: unknown\n",
	} {
		writeCards(t, root, "tasks/issue/001-owner.md", issueDoc("ISSUE-1", "Owner", fields))
		before := readTree(t, root)
		for _, opts := range []PromoteOptions{
			{AllOpen: true, DryRun: true}, {AllOpen: true},
			{Targets: []string{"ISSUE-1"}, DryRun: true}, {Targets: []string{"ISSUE-1"}},
		} {
			r, err := Promote(context.Background(), root, opts)
			if err != nil || len(r.Candidates)+len(r.Promoted) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason == "" {
				t.Fatalf("%q: %+v, %v", fields, r, err)
			}
		}
		if _, err := SelectState(root, "issue-promote", []string{"ISSUE-1"}); err == nil {
			t.Fatalf("explicit handoff accepted %q", fields)
		}
		if r, err := SelectState(root, "issue-promote", nil); err != nil || len(r.Candidates) != 0 {
			t.Fatalf("implicit handoff %q: %+v, %v", fields, r, err)
		}
		if readTree(t, root) != before {
			t.Fatalf("modified board for %q", fields)
		}
		if _, err := os.Stat(filepath.Join(root, ".git", "ce", "card-id-reservations")); !os.IsNotExist(err) {
			t.Fatalf("unexpected reservation for %q: %v", fields, err)
		}
	}
	writeCards(t, root, "tasks/issue/002-work.md", issueDoc("ISSUE-2", "Build monitor", "needs-human: false\n")+"\n## Completion Criteria\n- [ ] Check | verify: human — owner\n")
	r, err := Promote(context.Background(), root, PromoteOptions{AllOpen: true, Created: "2026-10-11"})
	if err != nil || len(r.Skipped) != 1 || len(r.Promoted) != 1 || r.Promoted[0].IssueID != "ISSUE-2" {
		t.Fatalf("mixed promotion: %+v, %v", r, err)
	}
}

func TestPromoteUsesCodecFenceAtEOF(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		root := t.TempDir()
		gitInitForTest(t, root)
		raw := func(id, extra string) string {
			return strings.ReplaceAll("---\nid: ISSUE-"+id+"\ntitle: Example\ntype: bug\n"+extra+"---", "\n", nl)
		}
		work, closed, human := raw("1", ""), raw("2", "resolution: fixed\n"), raw("3", "agent: human\n")
		writeCards(t, root, "tasks/issue/001-open.md", work, "tasks/issue/002-closed.md", closed, "tasks/issue/003-human.md", human)
		before := readTree(t, root)
		preview, err := Promote(context.Background(), root, PromoteOptions{AllOpen: true, DryRun: true})
		if err != nil || len(preview.Candidates) != 1 || preview.Candidates[0].IssueID != "ISSUE-1" || len(preview.Skipped) != 2 || readTree(t, root) != before {
			t.Fatalf("preview: %+v, %v", preview, err)
		}
		result, err := Promote(context.Background(), root, PromoteOptions{AllOpen: true, Created: "2026-10-11"})
		if err != nil || len(result.Promoted) != 1 || len(result.Skipped) != 2 {
			t.Fatalf("apply: %+v, %v", result, err)
		}
		want := strings.TrimSuffix(work, "---") + "promoted-to: [" + result.Promoted[0].TaskID + "]" + nl + "---"
		for path, expected := range map[string]string{"001-open.md": want, "002-closed.md": closed, "003-human.md": human} {
			got, err := os.ReadFile(filepath.Join(root, "tasks", "issue", path))
			if err != nil || string(got) != expected {
				t.Fatalf("%s: %q, %v", path, got, err)
			}
		}
	}
}
