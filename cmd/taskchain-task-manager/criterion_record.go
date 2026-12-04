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

const criterionBindUsage = "usage: taskchain-task-manager task criterion-bind --record FILE --repository ID --commit OID --card ID --digest SHA256 --runner ID --platform GOOS/GOARCH"

func taskCriterionBind(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, criterionBindUsage)
		return err
	}
	flags := flag.NewFlagSet("criterion-bind", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var target taskflow.CriterionEvidenceTarget
	recordPath := flags.String("record", "", "execution record JSON")
	flags.StringVar(&target.Repository, "repository", "", "expected repository ID")
	flags.StringVar(&target.Commit, "commit", "", "full commit OID")
	flags.StringVar(&target.CardID, "card", "", "card ID")
	flags.StringVar(&target.Digest, "digest", "", "criterion digest")
	flags.StringVar(&target.Runner, "runner", "", "expected runner ID")
	flags.StringVar(&target.Platform, "platform", "", "required GOOS/GOARCH")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *recordPath == "" || target.Commit == "" || target.CardID == "" ||
		target.Repository == "" || target.Digest == "" || target.Runner == "" || target.Platform == "" {
		return usagef("%s", criterionBindUsage)
	}
	record, err := readValidationInput(*recordPath, 256<<10)
	if err != nil {
		return fmt.Errorf("read criterion execution record: %w", err)
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	board, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	result, err := taskflow.BindCriterionRecord(ctx, root, board, target, record)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if !result.Accepted {
		return fmt.Errorf("criterion result did not pass")
	}
	return nil
}
