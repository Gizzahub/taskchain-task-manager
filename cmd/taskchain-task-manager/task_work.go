package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const workHelp = `Usage: taskchain-task-manager task work <action>
  track-dva --card ID --request ID --profile PROFILE --head-ref REF --base-ref REF
            --owner OWNER --next ACTION [--replace OLD_REQUEST] [--mode blocking|non-blocking]
  session [--json]    Read attention items from the current checkout (see session --help)
  refresh [--mode blocking] [--card ID]
  refresh --mode non-blocking [--card ID] [--request ID]
  forget --card ID --request ID [--mode blocking|non-blocking]

Track an existing DVA queue request on a doing or review card. Use full
refs/heads/... or refs/remotes/... names. The default mode is blocking.
Refresh checks all matching local records in the selected mode. A completed
refresh can still report pending CI. Inspect task board --work --json for
the observed state. A failed lookup leaves the result unknown.
Forget removes only the matching local record in the selected mode.
No action submits CI, changes a card or grants permission to resume.
See docs/work-view.md.
`

const workSessionHelp = `Usage: taskchain-task-manager task work session [--json]

Show items that need attention. Each state lists up to three numeric TASK IDs.
+N counts items without a displayed ID. Use --json for details.
This reads TASKS_DIR (default: tasks) in the current checkout.
Confirm the project's board and revision before interpreting the summary.
A tasks directory alone does not establish board adoption.
An empty result means no items to show in this session. Open cards may still exist.

Inspect tracker signals (no scan): taskchain-task-manager task discover --tracker unknown --json
For a confirmed local board:       taskchain-task-manager task board --work --json
`

func taskWork(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return usagef("%s", workHelp)
	}
	if args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		_, err := io.WriteString(out, workHelp)
		return err
	}
	if args[0] == "session" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := io.WriteString(out, workSessionHelp)
			return err
		}
		if len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
			return usagef("usage: taskchain-task-manager task work session [--json]")
		}
		root, err := os.Getwd()
		if err != nil {
			return err
		}
		rows, err := taskflow.SessionWork(ctx, root)
		if err != nil {
			return err
		}
		if len(args) == 2 {
			return taskflow.RenderWork(out, rows, true)
		}
		return taskflow.RenderSessionSummary(out, rows)
	}
	o := taskflow.DVAWork{Action: args[0]}
	fs := flag.NewFlagSet("work", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.Card, "card", "", "card ID")
	fs.StringVar(&o.Mode, "mode", "blocking", "blocking or non-blocking")
	switch o.Action {
	case "track-dva":
		fs.StringVar(&o.Profile, "profile", "", "DVA profile")
		fs.StringVar(&o.HeadRef, "head-ref", "", "candidate ref")
		fs.StringVar(&o.BaseRef, "base-ref", "", "target ref")
		fs.StringVar(&o.Owner, "owner", "", "next owner")
		fs.StringVar(&o.Next, "next", "", "next action")
		fs.StringVar(&o.Replace, "replace", "", "previous request ID")
		fallthrough
	case "forget":
		fs.StringVar(&o.Request, "request", "", "DVA request ID")
	case "refresh":
		fs.StringVar(&o.Request, "request", "", "DVA request ID")
	default:
		return usagef("unknown work action %q", o.Action)
	}
	if err := fs.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			_, err = io.WriteString(out, workHelp)
			return err
		}
		return usagef("%v", err)
	}
	if fs.NArg() != 0 || (o.Action != "refresh" && (o.Card == "" || o.Request == "")) ||
		(o.Action == "track-dva" && (o.Profile == "" || o.HeadRef == "" || o.BaseRef == "" || o.Owner == "" || o.Next == "")) {
		return usagef("%s", workHelp)
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	if err = taskflow.UpdateDVAWork(ctx, root, o); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "work %s completed\n", o.Action)
	return err
}
