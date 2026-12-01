package taskflow

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPytestProcessLogsDrainsOverflow(t *testing.T) {
	var dst bytes.Buffer
	logs := &pytestProcessLogs{writer: &dst, remaining: 3}
	for _, part := range []string{"abc", "def", "ghi"} {
		n, err := logs.Write([]byte(part))
		if n != len(part) || err != nil {
			t.Fatalf("write %q = %d, %v", part, n, err)
		}
	}
	if dst.String() != "abc\npytest process output truncated\n" {
		t.Fatalf("logged %q", dst.String())
	}
}

func TestRunPytestCriterionUsesPinnedSnapshot(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	dir := filepath.Join(root, "tasks", "todo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	card := "---\nid: TASK-007\ntitle: Example\n---\n\n## Completion Criteria\n\n- [ ] one | verify: `false`\n"
	if err := os.WriteFile(filepath.Join(dir, "007-example.md"), []byte(card), 0644); err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(root, "candidate.txt")
	if err := os.WriteFile(probe, []byte("committed"), 0644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "add", "tasks", "candidate.txt")
	gitAt(t, root, "commit", "-qm", "add card and fixture")
	if err := os.WriteFile(probe, []byte("uncommitted"), 0644); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	ctx := context.Background()
	plan, err := PlanCriteria(ctx, root, "tasks", commit, "TASK-007", "")
	if err != nil || len(plan.Criteria) != 1 {
		t.Fatalf("plan = %#v, %v", plan, err)
	}
	runner, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	request := pytestRunRequest{
		CriterionEvidenceTarget: CriterionEvidenceTarget{
			Repository: "example/project", Runner: "synthetic", Platform: runtime.GOOS + "/" + runtime.GOARCH,
			Commit: commit, CardID: plan.CardID, Digest: plan.Criteria[0].Digest,
		},
		Version: 1, Tree: plan.Tree, RunID: "7", TimeoutSeconds: 30,
		Argv: []string{runner, "-test.run=^TestPytestRunnerFixture$", "--", "--junitxml", "{junit}"},
	}
	t.Setenv("TASKCHAIN_PARENT_TEST_VALUE", "do-not-inherit")
	bundle, err := RunPytestCriterion(ctx, root, "tasks", fixtureJSON(t, request), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err = DecodePytestObservationBundle(fixtureJSON(t, bundle))
	if err != nil {
		t.Fatal(err)
	}
	var observation pytestObservation
	if err := decodeCriterionJSON(bundle.Observation, &observation); err != nil {
		t.Fatal(err)
	}
	status, err := pytestCriterionStatus(observation, bundle.JUnit)
	if err != nil || status != "pass" || observation.RunID != "7" || observation.Commit != commit {
		t.Fatalf("observation %#v: status = %q, %v", observation, status, err)
	}
	request.Tree = strings.Repeat("0", len(plan.Tree))
	if _, err := RunPytestCriterion(ctx, root, "tasks", fixtureJSON(t, request), io.Discard); err == nil {
		t.Fatal("ran a request with a different tree")
	}
	request.Tree, request.Platform = plan.Tree, "not/theworker"
	if _, err := RunPytestCriterion(ctx, root, "tasks", fixtureJSON(t, request), io.Discard); err == nil {
		t.Fatal("ran a request on the wrong platform")
	}
}

func TestPytestRunnerFixture(t *testing.T) {
	for index, arg := range os.Args {
		if arg != "--junitxml" || index+1 == len(os.Args) {
			continue
		}
		raw, err := os.ReadFile("candidate.txt")
		if err != nil || string(raw) != "committed" || os.Getenv("TASKCHAIN_PARENT_TEST_VALUE") != "" {
			t.Fatalf("fixture received unexpected source or environment: %q, %v", raw, err)
		}
		if err := os.WriteFile(os.Args[index+1], []byte(junitPass), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
}
