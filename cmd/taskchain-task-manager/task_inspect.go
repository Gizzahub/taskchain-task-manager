package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

// The host selects the tracker. A directory or issue route cannot grant board access.
func taskInspect(mode string, args []string, out, errOut io.Writer) int {
	tracker := os.Getenv("TASKCHAIN_TRACKER")
	seen := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Fprintf(out, "taskchain-task-manager task %s [--tracker local|external|none|unknown] [--json]\n", mode)
			fmt.Fprintln(out, "Read-only. The default tracker is unknown (top-level names only) unless TASKCHAIN_TRACKER is set.")
			fmt.Fprintln(out, "Use --tracker local only for a confirmed local board. Local inspection includes archived cards.")
			if mode == "diagnose" {
				fmt.Fprintln(out, "Check coverage and card paths before acting. A missing dependency may have been closed or merged into another card.")
			}
			return 0
		case "--json":
		case "--tracker":
			if seen || i+1 == len(args) || args[i+1] == "" {
				fmt.Fprintln(errOut, "--tracker requires one selection")
				return 2
			}
			seen = true
			i++
			tracker = args[i]
		default:
			fmt.Fprintf(errOut, "unknown option %q\n", args[i])
			return 2
		}
	}
	if tracker == "" {
		tracker = "unknown"
	}
	switch tracker {
	case "unknown", "local", "external", "none":
	default:
		fmt.Fprintln(errOut, "expected tracker local, external, none or unknown")
		return 2
	}
	report, err := taskflow.InspectBoard(".", tracker, mode)
	if err == nil {
		err = json.NewEncoder(out).Encode(report)
	}
	if err != nil {
		fmt.Fprintln(errOut, "Error:", err)
		return 1
	}
	return 0
}
