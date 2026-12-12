package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
	"io"
)

func runImportIDs(args []string, out, errOut io.Writer) int {
	return runImportIDsWithScan(args, out, errOut, githistory.Scan)
}

func runImportIDsWithScan(args []string, out, errOut io.Writer, scan func(context.Context, string, string) (githistory.Report, error)) int {
	flags := flag.NewFlagSet("import-ids", flag.ContinueOnError)
	flags.SetOutput(errOut)
	repo := flags.String("repo", "", "source Git repository root")
	board := flags.String("board", "tasks", "repository-relative historical board path")
	dir := flags.String("dir", "", "target board for permanent reservations")
	adopt := flags.Bool("adopt", false, "explicitly adopt target missing ID ledger")
	preview := flags.Bool("preview", false, "scan only, no target mutation")
	planRef := flags.String("plan-ref", "", "preview ID and relation changes at a full ref name")
	patch := flags.Bool("patch", false, "include a reversible migration patch in the preview")
	useCE := flags.Bool("ce-reservations", false, "include CE common-directory reservations in preview")
	lookup := flags.String("lookup", "", "resolve one current, legacy or proposed ID in the preview")
	asJSON := flags.Bool("json", false, "write JSON")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	planRequested, lookupRequested, ceRequested := false, false, false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "lookup" {
			lookupRequested = true
		}
		if f.Name == "ce-reservations" {
			ceRequested = true
		}
		if f.Name == "plan-ref" {
			planRequested = true
		}
	})
	if *patch && (!planRequested || !*useCE) {
		fmt.Fprintln(errOut, "--patch requires --plan-ref and --ce-reservations")
		return 2
	}
	if ((lookupRequested || ceRequested) && !planRequested) || (lookupRequested && *lookup == "") {
		fmt.Fprintln(errOut, "--ce-reservations and nonempty --lookup require --plan-ref")
		return 2
	}
	if planRequested && (!*preview || *planRef == "") {
		fmt.Fprintln(errOut, "--plan-ref requires --preview and a nonempty ref name")
		return 2
	}
	if flags.NArg() != 0 || !*asJSON || *repo == "" || *board == "" || (*preview && (*dir != "" || *adopt)) || (!*preview && *dir == "") {
		fmt.Fprintln(errOut, "expected import-ids --repo <root> --board <path> (--preview | --dir <target> [--adopt]) --json")
		return 2
	}
	report, err := scan(context.Background(), *repo, *board)
	if err != nil {
		fmt.Fprintln(errOut, "scan ID history:", err)
		return 1
	}
	result := struct {
		History     githistory.Report            `json:"history"`
		Migration   *githistory.Migration        `json:"migration,omitempty"`
		Lookup      *githistory.Identity         `json:"lookup,omitempty"`
		Reservation *taskstore.ReservationResult `json:"reservation,omitempty"`
	}{History: report}
	if planRequested {
		result.Migration, err = githistory.PlanWithPatch(context.Background(), *repo, *board, *planRef, report, *useCE, *patch)
		if err != nil {
			fmt.Fprintln(errOut, "plan ID migration:", err)
			return 1
		}
	}
	if lookupRequested {
		match, err := result.Migration.Resolve(*lookup)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		result.Lookup = &match
	}
	if !*preview {
		reservation, err := taskstore.ReserveIDs(*dir, report.IDs, *adopt)
		if err != nil {
			fmt.Fprintln(errOut, "reserve imported IDs:", err)
			return 1
		}
		result.Reservation = &reservation
	}
	if err := outputformat.Encode(out, result); err != nil {
		fmt.Fprintln(errOut, "write import result (reservations may be applied; repeat safely by union):", err)
		return 1
	}
	return 0
}
