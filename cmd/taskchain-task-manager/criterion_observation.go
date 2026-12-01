package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const criterionRunUsage = "usage: taskchain-task-manager task criterion-run-pytest --approved-request FILE"

func taskCriterionRunPytest(ctx context.Context, args []string, out, logs io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, criterionRunUsage)
		return err
	}
	flags := flag.NewFlagSet("criterion-run-pytest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	requestFile := flags.String("approved-request", "", "request supplied by the protected workflow")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *requestFile == "" {
		return usagef("%s", criterionRunUsage)
	}
	request, err := readValidationInput(*requestFile, 64<<10)
	if err != nil {
		return fmt.Errorf("read approved pytest request: %w", err)
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	board, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	bundle, err := taskflow.RunPytestCriterion(ctx, root, board, request, logs)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(bundle)
}
