package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

const improveCard = "---\nid: TASK-1\ntitle: Example\n---\n| **Status** | [~] In Progress |\n## Completion Criteria\n- [x] Implemented\n- [ ] Inspect | verify: human — maintainer\n"
const improveSource = "tasks/doing/001-example.md"

func improveSnapshot(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(".", func(name string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			m[name] = "dir"
			return nil
		}
		raw, err := os.ReadFile(name)
		m[name] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func improveSetup(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "tasks")
	t.Setenv("TASKCHAIN_TRACKER", "local")
	t.Setenv("TASKCHAIN_WRITER", taskflow.ProductWriter)
	if err := taskstore.Init("tasks"); err != nil {
		t.Fatal(err)
	}
	writeCardFile(t, improveSource, improveCard)
}
func improvePlan(t *testing.T) taskflow.ImprovementPlan {
	t.Helper()
	var out, diag bytes.Buffer
	before := improveSnapshot(t)
	if code := runTask([]string{"improve", "--json"}, &out, &diag); code != 0 || diag.Len() != 0 {
		t.Fatalf("preview: %d %s", code, diag.String())
	}
	var p taskflow.ImprovementPlan
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, improveSnapshot(t)) {
		t.Fatal("preview changed board")
	}
	return p
}

func TestImproveApprovedTransition(t *testing.T) {
	for _, owner := range []string{"worker", "-worker"} {
		t.Run(owner, func(t *testing.T) { approveAndRecover(t, owner) })
	}
}

func approveAndRecover(t *testing.T, owner string) {
	improveSetup(t)
	token := strings.Repeat("a", 32)
	if _, err := taskstore.ClaimResume("tasks", taskstore.ClaimRequest{ID: "TASK-1", Owner: owner, Token: token}); err != nil {
		t.Fatal(err)
	}
	p := improvePlan(t)
	if p.Check == nil || !p.Check.Valid || len(p.Items) != 1 || p.Items[0].Review == nil {
		t.Fatalf("%+v", p)
	}
	proposal, err := json.Marshal(p.Batch)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := taskflow.ParseBatchProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if check, err := taskflow.CheckBatchProposal(".", batch); err != nil || !check.Valid {
		t.Fatalf("%+v %v", check, err)
	}
	review := p.Items[0].Review
	args := []string{"--apply", "--tracker", "local", "--writer", taskflow.ProductWriter, "--id", "TASK-1", "--approve", review.Digest, "--owner", owner, "--request-id", strings.Repeat("b", 32), "--token-stdin"}
	if strings.HasPrefix(owner, "-") {
		args = append(args[:9:9], "--owner="+owner, "--request-id", strings.Repeat("b", 32), "--token-stdin")
	}
	call := func(mode string, args []string, want int) {
		t.Helper()
		before := improveSnapshot(t)
		var out, diag bytes.Buffer
		code := taskImprove(mode, args, strings.NewReader(token+"\n"), &out, &diag)
		if code != want || strings.Contains(out.String()+diag.String(), token) {
			t.Fatalf("got %d: %s %s", code, out.String(), diag.String())
		}
		if code != 0 && (out.Len() != 0 || !reflect.DeepEqual(before, improveSnapshot(t))) {
			t.Fatal("refusal changed state or emitted a result")
		}
	}
	call("improve", append(args, "--owner=other"), 2)
	call("improve", append(args, "--owner", "other"), 2)
	call("improve", []string{"--owner="}, 2)
	call("improve-guided", args, 2)
	call("improve", append(args, "--apply"), 2)
	call("improve", args[3:], 2)
	altered := append([]string{}, args...)
	altered[8] = strings.Repeat("0", 64)
	call("improve", altered, 1)
	writeCardFile(t, improveSource, improveCard+"Changed\n")
	call("improve", args, 1)
	writeCardFile(t, improveSource, improveCard)
	call("improve", args, 0)
	applied, err := os.ReadFile(review.Target)
	if err != nil || review.ResultSHA256 != fmt.Sprintf("%x", sha256.Sum256(applied)) || !strings.Contains(string(applied), "- [ ] Inspect") {
		t.Fatalf("wrong result %s %v", applied, err)
	}
	call("improve", args, 1)
	original := []string{"recover", "--dir", "tasks", "--id", "TASK-1", "--owner", owner, "--request-id", strings.Repeat("b", 32), "--from", "doing", "--to", "review", "--json", "--token-stdin"}
	beforeRecovery := improveSnapshot(t)
	for _, tc := range []struct {
		args  []string
		input string
		want  int
	}{
		{append(original, "--token", token), token, 2},
		{original, token + "extra", 2},
		{original, token + "\n", 0},
	} {
		var out, diag bytes.Buffer
		got := runTransition(tc.args, strings.NewReader(tc.input), &out, &diag)
		if got != tc.want || strings.Contains(out.String()+diag.String(), token) {
			t.Fatalf("recover exit %d, want %d", got, tc.want)
		}
		if got == 0 {
			var result taskstore.TransitionResult
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.RequestID != strings.Repeat("b", 32) || result.Path != "review/001-example.md" || result.Status != "completed" {
				t.Fatalf("unexpected recovery: %+v %v", result, err)
			}
		}
		if !reflect.DeepEqual(beforeRecovery, improveSnapshot(t)) {
			t.Fatal("recovery replayed a completed transition")
		}
	}
	if again := improvePlan(t); again.Batch != nil {
		t.Fatal("reviewed item still proposed")
	}
}

func TestImproveOwnerDecisions(t *testing.T) {
	for _, extra := range []string{"agent: human\n", "exec-tier: human\n", "needs-human: true\n", "needs-human: \"false\"\n", "<<: {needs-human: true}\n", "execution-mode: external\n", "depends-on: [TASK-9]\n", "blocked-by: [TASK-2]\n", "execution-mode: decision\n"} {
		t.Run(extra, func(t *testing.T) {
			improveSetup(t)
			writeCardFile(t, improveSource, strings.Replace(improveCard, "title:", extra+"title:", 1))
			if p := improvePlan(t); p.Batch != nil {
				t.Fatalf("unexpected write proposal: %+v", p)
			}
		})
	}
	improveSetup(t)
	t.Setenv("TASKCHAIN_WRITER", "other")
	if p := improvePlan(t); p.Batch != nil || len(p.Items) != 1 {
		t.Fatalf("other writer: %+v", p)
	}
	t.Setenv("TASKCHAIN_WRITER", taskflow.ProductWriter)
	writeCardFile(t, "tasks/blocked/002-other.md", strings.Replace(improveCard, "TASK-1", "TASK-2", 1))
	if p := improvePlan(t); len(p.Items) != 2 || p.Batch == nil || len(p.Batch.Units) != 1 {
		t.Fatalf("mixed board: %+v", p)
	}
	writeCardFile(t, "tasks/todo/003-copy.md", strings.Replace(improveCard, "TASK-1", "TASK-01", 1))
	if p := improvePlan(t); p.Batch != nil {
		t.Fatal("ambiguous identity accepted")
	}
}

func TestImproveGuidedRouting(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TASKS_DIR", "/invalid")
	t.Setenv("TASKCHAIN_TRACKER", "")
	t.Setenv("TASKCHAIN_WRITER", "")
	for _, choice := range []string{"external", "none", ""} {
		var out, diag bytes.Buffer
		code := taskImprove("improve-guided", []string{"--interactive"}, strings.NewReader(choice+"\n"), &out, &diag)
		if choice == "" {
			if code != 2 || out.Len() != 0 {
				t.Fatal("cancellation ignored")
			}
		} else if code != 0 || !strings.Contains(out.String(), `"coverage":"not-scanned"`) {
			t.Fatal(out.String(), diag.String())
		}
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Fatal("initialized unselected board")
	}
	improveSetup(t)
	t.Setenv("TASKCHAIN_TRACKER", "unknown")
	t.Setenv("TASKCHAIN_WRITER", "unknown")
	var out, diag bytes.Buffer
	code := taskImprove("improve-guided", []string{"--interactive"}, strings.NewReader("local\ntaskchain-task-manager\n"), &out, &diag)
	if code != 0 || !strings.Contains(out.String(), `"decision":"confirm-implementation"`) {
		t.Fatal(out.String(), diag.String())
	}
}
