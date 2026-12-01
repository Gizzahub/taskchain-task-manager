package taskruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlanHandoffObservesExactExecutionWithoutMutation(t *testing.T) {
	primary, linked := canonicalTestRepo(t, false)
	root := filepath.Join(filepath.Dir(primary), "worktrees", "sample")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	owner := Owner{Actor: "first", Host: "host-a", Kind: "agent"}
	successor := Owner{Actor: "second", Host: "host-a", Kind: "agent"}
	const branch = "dev/first/host-a/fix/sample-task"
	taskDir := expectedWorktreePath(root, branch)
	canonicalTestGit(t, primary, "worktree", "add", "--quiet", "-b", branch, taskDir)
	head := strings.TrimSpace(canonicalTestGit(t, primary, "rev-parse", "HEAD"))
	cfg := filepath.Join(primary, ConfigFile)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	declaration := "schema-version: 5\nrepository-id: sample\nintegration-provider: gz-git\nintegration-network-policy: allow\n"
	if err := os.WriteFile(cfg, []byte(declaration), 0o644); err != nil {
		t.Fatal(err)
	}
	canonicalTestGit(t, primary, "add", "--", ConfigFile)
	canonicalTestGit(t, primary, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic runtime declaration")
	store := newStateStore(filepath.Join(primary, ".git"))
	started := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	execution := Execution{
		Task: "sample-task", Type: "fix", Purpose: PurposeDelivery, Source: "synthetic",
		Owner: owner, Branch: branch, Worktree: taskDir, StartedAt: started, UpdatedAt: started,
	}
	if err := store.save([]Execution{execution}); err != nil {
		t.Fatal(err)
	}
	receipt := Receipt{
		Operation: "start", Status: StatusActive, Task: execution.Task, Owner: owner, Branch: branch,
		Worktree: taskDir, Purpose: execution.Purpose, Source: execution.Source, ExecutionType: execution.Type,
		ExecutionStartedAt: &started, CreatedAt: started,
	}
	if err := store.appendReceipt(receipt); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	service := NewService(primary, canonicalQueryRunner{mutate: func(req CommandRequest, _ *CommandResult) {
		if req.Command != "git" {
			t.Errorf("unexpected observation command %q", req.Command)
		}
		for _, arg := range req.Args {
			if arg == "status" || arg == "diff" {
				t.Errorf("worktree content read: %v", req.Args)
			}
		}
	}})
	plan, err := service.PlanHandoff(ctx, execution.Task, successor, head)
	if err != nil || plan.SchemaVersion != 1 || plan.RepositoryID != "sample" || plan.Checkpoint != head ||
		plan.Successor != successor || plan.Generation.Branch != branch || !plan.Generation.StartedAt.Equal(started) || !plan.RevalidateRequired {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if got := strings.TrimSpace(canonicalTestGit(t, taskDir, "rev-parse", "HEAD")); got != head {
		t.Fatalf("checkpoint changed to %q", got)
	}
	if changed, err := store.load(); err != nil || len(changed) != 1 || changed[0] != execution {
		t.Fatalf("execution changed: %+v, %v", changed, err)
	}
	if _, err := service.PlanHandoff(ctx, execution.Task, successor, strings.Repeat("f", len(head))); err == nil {
		t.Fatal("accepted a mismatched checkpoint")
	}
	if _, err := NewService(linked, NewExecutor()).PlanHandoff(ctx, execution.Task, successor, head); err == nil {
		t.Fatal("accepted a linked checkout as the primary")
	}
	receipt.Status = StatusFinishing
	if err := store.appendReceipt(receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PlanHandoff(ctx, execution.Task, successor, head); err == nil {
		t.Fatal("accepted a finishing execution")
	}
}

func TestDecodeHandoffRepositoryIDRejectsAmbiguousDeclarations(t *testing.T) {
	for _, data := range []string{
		"schema-version: 5\nrepository-id: sample\nrepository-id: other\n",
		"schema-version: 7\nrepository-id: sample\n",
		"schema-version: 5\nrepository-id: Sample\n",
		"schema-version: 5\nrepository-id: sample\n---\nrepository-id: other\n",
	} {
		if _, err := decodeHandoffRepositoryID([]byte(data)); err == nil {
			t.Fatalf("accepted ambiguous identity: %q", data)
		}
	}
}
