package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const criterionVerifyUsage = "usage: taskchain-task-manager task criterion-verify --receipt FILE --key PEM --repository ID --commit OID --card ID --digest SHA256 --runner ID --platform GOOS/GOARCH"

func taskCriterionVerify(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, criterionVerifyUsage)
		return err
	}
	flags := flag.NewFlagSet("criterion-verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var target taskflow.CriterionEvidenceTarget
	receiptPath := flags.String("receipt", "", "signed DSSE envelope")
	keyPath := flags.String("key", "", "trusted Ed25519 PKIX public key")
	flags.StringVar(&target.Repository, "repository", "", "expected repository ID")
	flags.StringVar(&target.Commit, "commit", "", "full commit OID")
	flags.StringVar(&target.CardID, "card", "", "card ID")
	flags.StringVar(&target.Digest, "digest", "", "criterion digest")
	flags.StringVar(&target.Runner, "runner", "", "expected runner ID")
	flags.StringVar(&target.Platform, "platform", "", "required GOOS/GOARCH")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *receiptPath == "" || *keyPath == "" || target.Commit == "" ||
		target.CardID == "" || target.Repository == "" || target.Digest == "" || target.Runner == "" || target.Platform == "" {
		return usagef("%s", criterionVerifyUsage)
	}
	receipt, err := readValidationInput(*receiptPath, 256<<10)
	if err != nil {
		return fmt.Errorf("read criterion receipt: %w", err)
	}
	key, err := readValidationInput(*keyPath, 8<<10)
	if err != nil {
		return fmt.Errorf("read criterion public key: %w", err)
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	board, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	result, err := taskflow.VerifyCriterionEvidence(ctx, root, board, target, receipt, key)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if !result.Accepted {
		return fmt.Errorf("signed criterion result did not pass")
	}
	return nil
}
