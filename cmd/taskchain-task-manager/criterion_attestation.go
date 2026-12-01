package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const criterionAttestUsage = "usage: taskchain-task-manager task criterion-attest-pytest (--bundle FILE | --observation FILE [--junit FILE]) --signing-key PEM"

func taskCriterionAttestPytest(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, criterionAttestUsage)
		return err
	}
	flags := flag.NewFlagSet("criterion-attest-pytest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	observationPath := flags.String("observation", "", "trusted runner observation")
	junitPath := flags.String("junit", "", "runner's pytest JUnit report")
	bundlePath := flags.String("bundle", "", "trusted runner observation bundle")
	keyPath := flags.String("signing-key", "", "protected Ed25519 signing key")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *keyPath == "" || (*observationPath == "") == (*bundlePath == "") ||
		(*bundlePath != "" && *junitPath != "") {
		return usagef("%s", criterionAttestUsage)
	}
	observation, junit, err := readPytestAttestationInput(*observationPath, *junitPath, *bundlePath)
	if err != nil {
		return err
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

func readPytestAttestationInput(observationPath, junitPath, bundlePath string) ([]byte, []byte, error) {
	if bundlePath != "" {
		raw, err := readValidationInput(bundlePath, taskflow.MaxPytestBundleBytes)
		if err != nil {
			return nil, nil, fmt.Errorf("read trusted runner bundle: %w", err)
		}
		bundle, err := taskflow.DecodePytestObservationBundle(raw)
		return bundle.Observation, bundle.JUnit, err
	}
	observation, err := readValidationInput(observationPath, 64<<10)
	if err != nil {
		return nil, nil, fmt.Errorf("read trusted runner observation: %w", err)
	}
	if junitPath == "" {
		return observation, nil, nil
	}
	junit, err := readValidationInput(junitPath, taskflow.MaxPytestJUnitBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("read pytest JUnit report: %w", err)
	}
	return observation, junit, nil
}
