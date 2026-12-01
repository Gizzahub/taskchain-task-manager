package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const criterionAttestUsage = "usage: taskchain-task-manager task criterion-attest-pytest --observation FILE [--junit FILE] --signing-key PEM"

func taskCriterionAttestPytest(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, criterionAttestUsage)
		return err
	}
	flags := flag.NewFlagSet("criterion-attest-pytest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	observationPath := flags.String("observation", "", "trusted runner observation")
	junitPath := flags.String("junit", "", "runner's pytest JUnit report")
	keyPath := flags.String("signing-key", "", "protected Ed25519 signing key")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *observationPath == "" || *keyPath == "" {
		return usagef("%s", criterionAttestUsage)
	}
	observation, err := readValidationInput(*observationPath, 64<<10)
	if err != nil {
		return fmt.Errorf("read trusted runner observation: %w", err)
	}
	var junit []byte
	if *junitPath != "" {
		junit, err = readValidationInput(*junitPath, 16<<20)
		if err != nil {
			return fmt.Errorf("read pytest JUnit report: %w", err)
		}
	}
	key, err := readValidationInput(*keyPath, 8<<10)
	if err != nil {
		return fmt.Errorf("read protected signing key: %w", err)
	}
	defer clear(key)
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	board, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	receipt, err := taskflow.AttestPytestCriterion(ctx, root, board, observation, junit, key)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(receipt))
	return err
}
