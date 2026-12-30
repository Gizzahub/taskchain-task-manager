package main

import (
	"errors"
	"flag"
	"fmt"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
	"io"
	"strings"
)

type repeatedString []string

func (r *repeatedString) String() string         { return strings.Join(*r, ",") }
func (r *repeatedString) Set(value string) error { *r = append(*r, value); return nil }

// entryList wraps the one pair of commands whose payload is a sequence rather
// than a record. A bare array has no top level to carry the stdout format
// version, so list and ready name their sequence here instead. The field is
// "entries" because taskstore calls the element an Entry; "tasks" would have
// been narrower than the type, which also carries plans and issues.
type entryList struct {
	Entries []taskstore.Entry `json:"entries"`
}

const queueHelp = `
agentRunnableCount=0 alone cannot establish completion.
Check needsScope for missing paths and runnable for entries with needsHuman=true.
For review and waiting work, run taskchain-task-manager task board --work --json
from the repository root with TASKS_DIR set to a relative path to the same board as --dir.
Check the cards for required human verification.
`

func runStore(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	dir := flags.String("dir", "tasks", "task board directory")
	asJSON := flags.Bool("json", false, "write JSON")
	var title, id, kind, module, category *string
	var dependsOn repeatedString
	var profile createProfileFlags
	if args[0] == "create" {
		title = flags.String("title", "", "task title")
		id = flags.String("id", "", "optional canonical task ID")
		kind = flags.String("kind", "", "card kind: task, plan, issue, backlog (default task or explicit ID kind)")
		module = flags.String("module", "", "explicitly declared board module")
		category = flags.String("category", "", "relative category inside module zone (requires --module)")
		flags.Var(&dependsOn, "depends-on", "canonical prerequisite task ID (repeatable)")
		profile.register(flags)
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if args[0] == "queue" {
				fmt.Fprint(errOut, queueHelp)
			}
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || !*asJSON || *dir == "" {
		fmt.Fprintln(errOut, "expected --dir <board> --json and no positional arguments")
		return 2
	}
	var result any
	var err error
	switch args[0] {
	case "init":
		err = taskstore.Init(*dir)
		result = struct {
			Directory string `json:"directory"`
		}{*dir}
	case "list":
		var entries []taskstore.Entry
		entries, err = taskstore.List(*dir)
		result = entryList{Entries: entries}
	case "ready":
		var entries []taskstore.Entry
		entries, err = taskstore.Ready(*dir)
		result = entryList{Entries: entries}
	case "queue":
		result, err = taskstore.Queue(*dir)
	case "create":
		if *title == "" {
			fmt.Fprintln(errOut, "create requires --title")
			return 2
		}
		if profile.mentioned(flags) && *profile.config == "" {
			fmt.Fprintln(errOut, "create profile options require a nonempty --config")
			return 2
		}
		template, loadErr := profile.load()
		if loadErr != nil {
			fmt.Fprintln(errOut, "create config:", loadErr)
			return 1
		}
		result, err = taskstore.Create(*dir, taskstore.CreateRequest{ID: *id, Title: *title, DependsOn: dependsOn, Kind: *kind, Template: template, Module: *module, Category: *category})
	default:
		fmt.Fprintln(errOut, "unknown store command:", args[0])
		return 2
	}
	if err != nil {
		fmt.Fprintln(errOut, args[0]+":", err)
		return 1
	}
	if err := outputformat.Encode(out, result); err != nil {
		fmt.Fprintln(errOut, "write result:", err)
		return 1
	}
	return 0
}
