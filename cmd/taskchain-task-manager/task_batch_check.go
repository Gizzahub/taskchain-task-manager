package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const maxBatchProposalBytes = 1 << 20

const batchCheckHelp = `Usage: taskchain-task-manager task batch-check <proposal.json> [--json]

Compare a batch or residual-work proposal with the current board and print
every structural violation. Reads only: no card is changed, no card command
runs. A valid structure does not mean the grouped cards belong together; the
report names the items another reviewer still has to judge.

Exit: 0 no violation, 1 violations found, 2 the check could not run.
`

// errBatchViolations carries exit 1 for a report already printed on stdout.
var errBatchViolations = errors.New("the proposal has structural violations")

func taskBatchCheck(args []string, out io.Writer) error {
	path, asJSON := "", false
	for _, arg := range args {
		switch {
		case arg == "--help" || arg == "-h":
			_, err := fmt.Fprint(shortWriteErrorWriter{out}, batchCheckHelp)
			return err
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "-"):
			return usagef("unknown flag: %s (valid: --json, --help, -h)", arg)
		case path != "":
			return usagef("batch-check takes one proposal file, got a second: %s", arg)
		default:
			path = arg
		}
	}
	if path == "" {
		return usagef("batch-check needs a proposal file")
	}
	raw, err := readBatchProposal(path)
	if err != nil {
		return usagef("%w", err)
	}
	proposal, err := taskflow.ParseBatchProposal(raw)
	if err != nil {
		return usagef("%w", err)
	}
	root, err := os.Getwd()
	if err != nil {
		return usagef("get working directory: %w", err)
	}
	report, err := taskflow.CheckBatchProposal(root, proposal)
	if err != nil {
		return usagef("%w", err)
	}
	if asJSON {
		err = taskflow.RenderBatchCheckJSON(shortWriteErrorWriter{out}, report)
	} else {
		err = taskflow.RenderBatchCheckText(out, report)
	}
	if err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	if !report.Valid {
		return errBatchViolations
	}
	return nil
}

func readBatchProposal(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read batch proposal: %w", err)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxBatchProposalBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read batch proposal: %w", err)
	}
	if len(raw) > maxBatchProposalBytes {
		return nil, fmt.Errorf("read batch proposal: larger than %d bytes", maxBatchProposalBytes)
	}
	return raw, nil
}
