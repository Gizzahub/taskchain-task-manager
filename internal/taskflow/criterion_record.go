package taskflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// criterionExecutionRecord is an account a runner already produced. Binding it
// does not execute a command and does not require a signing key.
type criterionExecutionRecord struct {
	Version     int    `json:"version"`
	Repository  string `json:"repository"`
	Commit      string `json:"commit"`
	Tree        string `json:"tree"`
	CardID      string `json:"cardId"`
	Digest      string `json:"criterionDigest"`
	Runner      string `json:"runner"`
	RunID       string `json:"runId"`
	Platform    string `json:"platform"`
	Finished    string `json:"finished"`
	Worktree    string `json:"worktree"`
	Executed    bool   `json:"executed"`
	ExitCode    *int   `json:"exitCode"`
	Disposition string `json:"disposition"`
}

// BindCriterionRecord binds one existing execution record to the single
// unchecked machine criterion named by target. The commit and criterion are
// read again from Git. A changed commit or criterion, a dirty worktree, or a
// record that does not finish after that commit is rejected. This does not
// modify the card and does not re-execute checked bindings.
func BindCriterionRecord(ctx context.Context, root, board string, target CriterionEvidenceTarget, record []byte) (VerifiedCriterionEvidence, error) {
	if strings.TrimSpace(target.Repository) == "" || strings.TrimSpace(target.Runner) == "" ||
		!validCriterionPlatform(target.Platform) || !validCriterionDigest(target.Digest) {
		return VerifiedCriterionEvidence{}, fmt.Errorf("repository, runner, GOOS/GOARCH platform and criterion digest are required")
	}
	var body criterionExecutionRecord
	if err := decodeCriterionJSON(record, &body); err != nil {
		return VerifiedCriterionEvidence{}, fmt.Errorf("decode criterion execution record: %w", err)
	}
	status, err := deriveCriterionRecordStatus(body)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	if body.Version != 1 || strings.TrimSpace(body.RunID) == "" {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion execution record requires version 1 and a run ID")
	}
	if body.Worktree != "clean" && body.Worktree != "dirty" {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion execution record worktree must be clean or dirty")
	}
	finished, err := time.Parse(time.RFC3339Nano, body.Finished)
	if err != nil {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion execution record finished time is not RFC3339")
	}
	plan, err := PlanCriteria(ctx, root, board, target.Commit, target.CardID, target.Digest)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	target.CardID = plan.CardID
	if body.Repository != target.Repository || body.Commit != target.Commit || body.Tree != plan.Tree ||
		body.CardID != target.CardID || body.Digest != target.Digest || body.Runner != target.Runner ||
		body.Platform != target.Platform || len(plan.Criteria) != 1 || plan.Criteria[0].Digest != target.Digest {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion execution record does not match the requested repository, commit, tree, card, digest, runner and platform")
	}
	idCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resolved, err := resolveSnapshotCommit(idCtx, root, target.Commit)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	if resolved != target.Commit {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion commit does not match the snapshot commit")
	}
	dated, err := gitOutput(idCtx, root, "--no-replace-objects", "--no-lazy-fetch", "log", "-1", "--format=%cI", "--end-of-options", target.Commit)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	commitDated, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(dated))
	if err != nil {
		return VerifiedCriterionEvidence{}, fmt.Errorf("commit date %q is not RFC3339", strings.TrimSpace(dated))
	}
	verdict := deriveGatesTheCommit(finished, commitDated, body.Worktree, "yes")
	if !strings.HasPrefix(verdict, "yes") {
		return VerifiedCriterionEvidence{}, errors.New(verdict)
	}
	sum := sha256.Sum256(record)
	return VerifiedCriterionEvidence{
		criterionResult: criterionResult{
			CriterionEvidenceTarget: target, Version: 1, Tree: plan.Tree, RunID: body.RunID, Status: status,
		},
		ReceiptSHA256: hex.EncodeToString(sum[:]),
		Accepted:      status == "pass",
	}, nil
}

func deriveCriterionRecordStatus(record criterionExecutionRecord) (string, error) {
	switch {
	case !record.Executed && record.ExitCode == nil && record.Disposition == "not-run":
		return "not-run", nil
	case !record.Executed && record.ExitCode == nil && record.Disposition == "skipped":
		return "skipped", nil
	case record.Executed && record.ExitCode != nil && record.Disposition == "" && *record.ExitCode == 0:
		return "pass", nil
	case record.Executed && record.ExitCode != nil && record.Disposition == "" && *record.ExitCode != 0:
		return "fail", nil
	default:
		return "", fmt.Errorf("criterion execution record contradicts its execution, exit and disposition")
	}
}
