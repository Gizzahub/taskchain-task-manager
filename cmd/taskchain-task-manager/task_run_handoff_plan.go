package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskruntime"
)

const runHandoffPlanUsage = "usage: taskchain-task-manager task run-handoff-plan --task ID --to-actor ACTOR --to-host HOST --to-kind agent|human --checkpoint OID"

func taskRunHandoffPlan(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, runHandoffPlanUsage+"\n\nPrint the observed execution, intended successor, and exact checkpoint as JSON. An authorized handoff must revalidate this snapshot before making changes.")
		return err
	}
	flags := flag.NewFlagSet("run-handoff-plan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	task := flags.String("task", "", "explicit task ID")
	checkpoint := flags.String("checkpoint", "", "full checkpoint commit OID")
	var successor taskruntime.Owner
	flags.StringVar(&successor.Actor, "to-actor", "", "successor actor")
	flags.StringVar(&successor.Host, "to-host", "", "successor host")
	flags.StringVar(&successor.Kind, "to-kind", "", "successor kind")
	if err := flags.Parse(args); err != nil {
		return usagef("%v", err)
	}
	if flags.NArg() != 0 || *task == "" || *checkpoint == "" || !successor.Valid() || (successor.Kind != "agent" && successor.Kind != "human") {
		return usagef("%s", runHandoffPlanUsage)
	}
	svc, err := newRunService()
	if err != nil {
		return err
	}
	plan, err := svc.PlanHandoff(ctx, *task, successor, *checkpoint)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(plan)
}
