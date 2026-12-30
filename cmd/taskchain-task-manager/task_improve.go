package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const improveHelp = `taskchain-task-manager task improve [--tracker local|external|none|unknown] [--writer taskchain-task-manager|other|unknown] [--json]
taskchain-task-manager task improve-guided [--interactive] [--tracker ...] [--writer ...] [--json]
taskchain-task-manager task improve --apply --tracker local --writer taskchain-task-manager --id TASK-N --approve DIGEST --owner OWNER --request-id ID --token-stdin

Preview is read-only. Guided selection never applies a change. Apply requires
one approved proposal, an existing claim and its token on standard input.
For a claim owner starting with a hyphen, use --owner=-name.
`

func taskImprove(mode string, args []string, in io.Reader, out, diag io.Writer) int {
	opts := map[string]string{}
	for i := 0; i < len(args); i++ {
		key := args[i]
		owner, inline := strings.CutPrefix(key, "--owner=")
		if inline {
			key = "--owner"
		}
		if _, ok := opts[key]; ok {
			fmt.Fprintln(diag, "duplicate option", key)
			return 2
		}
		if inline {
			if owner == "" {
				fmt.Fprintln(diag, "missing value for", key)
				return 2
			}
			opts[key] = owner
			continue
		}
		switch key {
		case "-h", "--help":
			fmt.Fprint(out, improveHelp)
			return 0
		case "--json", "--apply", "--token-stdin", "--interactive":
			opts[key] = "yes"
		case "--tracker", "--writer", "--id", "--approve", "--owner", "--request-id":
			i++
			if i == len(args) || args[i] == "" || strings.HasPrefix(args[i], "-") {
				fmt.Fprintln(diag, "missing value for", key)
				return 2
			}
			opts[key] = args[i]
		default:
			fmt.Fprint(diag, improveHelp)
			return 2
		}
	}
	if opts["--apply"] != "" {
		if mode != "improve" || opts["--interactive"] != "" || opts["--tracker"] != "local" || opts["--writer"] != taskflow.ProductWriter || opts["--token-stdin"] == "" || opts["--approve"] == "" || opts["--id"] == "" || opts["--owner"] == "" || opts["--request-id"] == "" {
			fmt.Fprint(diag, improveHelp)
			return 2
		}
		token, err := readClaimInput(in)
		if err != nil {
			fmt.Fprintln(diag, err)
			return 2
		}
		result, err := taskflow.ApplyReview(".", "local", taskflow.ProductWriter, opts["--id"], opts["--approve"], opts["--owner"], token, opts["--request-id"])
		if err != nil {
			fmt.Fprintln(diag, "improve:", err, "Check the original request before retrying.")
			return 1
		}
		if err := json.NewEncoder(out).Encode(result); err != nil {
			fmt.Fprintln(diag, "applied; use recover with the original request, not a new apply:", err)
			return 3
		}
		return 0
	}
	for _, key := range []string{"--token-stdin", "--approve", "--owner", "--request-id", "--id"} {
		if opts[key] != "" {
			fmt.Fprintln(diag, key, "requires --apply")
			return 2
		}
	}
	tracker, writer := opts["--tracker"], opts["--writer"]
	if tracker == "" {
		tracker = os.Getenv("TASKCHAIN_TRACKER")
	}
	if writer == "" {
		writer = os.Getenv("TASKCHAIN_WRITER")
	}
	if tracker == "" {
		tracker = "unknown"
	}
	if writer == "" {
		writer = "unknown"
	}
	if opts["--interactive"] != "" {
		if mode != "improve-guided" {
			fmt.Fprint(diag, improveHelp)
			return 2
		}
		scan := bufio.NewScanner(in)
		if tracker == "unknown" {
			fmt.Fprintln(diag, "Declared tracker? local / external / none (empty cancels)")
			if !scan.Scan() || scan.Text() == "" {
				fmt.Fprintln(diag, "selection cancelled")
				return 2
			}
			tracker = scan.Text()
		}
		if tracker == "local" && writer == "unknown" {
			fmt.Fprintln(diag, "Declared writer? taskchain-task-manager / other / unknown (empty cancels)")
			if !scan.Scan() || scan.Text() == "" {
				fmt.Fprintln(diag, "selection cancelled")
				return 2
			}
			writer = scan.Text()
		}
	}
	if tracker != "local" && tracker != "external" && tracker != "none" && tracker != "unknown" || writer != "unknown" && writer != "other" && writer != taskflow.ProductWriter {
		fmt.Fprint(diag, improveHelp)
		return 2
	}
	if tracker != "local" {
		writer = "unknown"
	}
	plan, err := taskflow.PlanImprovements(".", tracker, writer)
	if err != nil {
		fmt.Fprintln(diag, "improve:", err)
		return 1
	}
	var result any = plan
	if mode == "improve-guided" {
		steps := []string{plan.Next}
		switch tracker {
		case "none":
			steps = append(steps, "Only for an explicit new adoption, choose a board directory and use the separate init command.")
		case "local":
			if writer == "unknown" {
				steps = append(steps, "Identify the authorized writer before proposing transitions.")
			}
			if writer == taskflow.ProductWriter {
				steps = append(steps, "Verify the implementation, destination and remaining checks. Approve one exact review digest separately. Keep the original request ID for recovery.")
			}
		}
		result = struct {
			Plan  taskflow.ImprovementPlan `json:"plan"`
			Steps []string                 `json:"steps"`
		}{plan, steps}
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		fmt.Fprintln(diag, err)
		return 1
	}
	return 0
}
