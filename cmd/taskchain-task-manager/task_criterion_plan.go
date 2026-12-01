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

func taskCriterionPlan(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, `usage: taskchain-task-manager task criterion-plan --commit OID --card ID [--digest SHA256]

Read unchecked machine criteria from one committed card and print their
versioned digests as JSON. Pass --digest to select one known criterion.
The command does not execute criteria, grant permission, or record a verdict.`)
		return err
	}
	flags := flag.NewFlagSet("criterion-plan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	commit := flags.String("commit", "", "full commit OID")
	card := flags.String("card", "", "canonical card ID")
	digest := flags.String("digest", "", "criterion digest")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *commit == "" || *card == "" {
		return usagef("criterion-plan requires --commit OID and --card ID")
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	board, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	plan, err := taskflow.PlanCriteria(ctx, root, board, *commit, *card, *digest)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(plan)
}
