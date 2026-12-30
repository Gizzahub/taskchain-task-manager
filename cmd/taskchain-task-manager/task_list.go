package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

const listUsage = "usage: taskchain-task-manager task list [--status pending|in-progress|review|blocked|done|cancelled] [--priority P0|P1|P2|P3] [--category CATEGORY] [--kind task|issue|plan|backlog] [--state open|blocked|promoted|resolved] [--summary] [--json]\n       taskchain-task-manager task list --origin-key K --json"

func taskList(args []string, out io.Writer) error {
	opts, filter, err := parseTaskListArgs(args, out)
	if err != nil || opts.help {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	if opts.originKey != "" {
		return listOriginKey(out, root, opts.originKey)
	}
	if !filter.Active() && !opts.summary {
		if opts.asJSON {
			return taskflow.ListJSON(out, root)
		}
		return taskflow.ListText(out, root)
	}
	cards, err := taskflow.FilterCards(root, filter)
	if err != nil {
		return err
	}
	if opts.summary {
		return taskflow.RenderListSummary(out, cards, opts.asJSON)
	}
	if opts.asJSON {
		return taskflow.RenderFilteredJSON(out, root, cards)
	}
	taskflow.RenderFilteredList(out, root, cards, filter)
	return nil
}

type listOpts struct {
	originKey string
	filtered  bool
	asJSON    bool
	summary   bool
	help      bool
}

func parseTaskListArgs(args []string, out io.Writer) (listOpts, taskflow.ListFilter, error) {
	var opts listOpts
	var filter taskflow.ListFilter
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--help", "-h":
			fmt.Fprintln(out, listUsage)
			return listOpts{help: true}, filter, nil
		case "--json":
			opts.asJSON = true
		case "--summary":
			opts.summary = true
		case "--origin-key":
			if opts.originKey != "" {
				return opts, filter, usagef("--origin-key may be supplied only once")
			}
			value, err := flagValue(args, i)
			if err != nil || value == "" || strings.HasPrefix(value, "--") {
				return opts, filter, usagef("--origin-key needs a value")
			}
			opts.originKey = value
			i++
		case "--status", "--priority", "--category", "--kind", "--state":
			opts.filtered = true
			value, err := flagValue(args, i)
			if err != nil {
				return opts, filter, err
			}
			i++
			switch arg {
			case "--status":
				if !oneOf(value, "pending", "in-progress", "review", "blocked", "done", "cancelled") {
					err := fmt.Errorf("unknown --status value: %s (valid: pending, in-progress, review, blocked, done, cancelled)", value)
					if value == "todo" {
						return opts, filter, fmt.Errorf("%w\nUse --status pending for pending cards or --category todo for a category named todo.", err)
					}
					return opts, filter, err
				}
				filter.Status = value
			case "--priority":
				if !oneOf(value, "P0", "P1", "P2", "P3") {
					return opts, filter, fmt.Errorf("unknown --priority value: %s (valid: P0, P1, P2, P3)", value)
				}
				filter.Priority = value
			case "--category":
				filter.Category = value
			case "--kind":
				if !oneOf(value, "task", "issue", "plan", "backlog") {
					return opts, filter, fmt.Errorf("unknown --kind value: %s (valid: task, issue, plan, backlog)", value)
				}
				filter.Kind = value
			case "--state":
				if !oneOf(value, "open", "blocked", "promoted", "resolved") {
					return opts, filter, fmt.Errorf("unknown --state value: %s (valid: open, blocked, promoted, resolved)", value)
				}
				filter.State = value
			}
		default:
			if strings.HasPrefix(arg, "-") {
				err := fmt.Errorf("unknown flag: %s (valid: --status, --priority, --category, --kind, --state, --summary, --origin-key, --json, --help, -h)", arg)
				if arg == "--limit" {
					return opts, filter, fmt.Errorf("%w\nUse task list --summary for shorter output with counts for all matching cards. Use task recommend --limit N for up to N ranked recommendations.", err)
				}
				return opts, filter, err
			}
			return opts, filter, usagef("unexpected argument: %s", arg)
		}
	}
	if opts.originKey != "" && (!opts.asJSON || opts.summary || opts.filtered) {
		return opts, filter, usagef("--origin-key requires --json and cannot be combined with other filters or --summary")
	}
	return opts, filter, nil
}

func listOriginKey(out io.Writer, root, key string) error {
	cards, err := taskflow.FindOriginKey(root, key)
	if errors.Is(err, taskflow.ErrNewCardInput) {
		return usagef("%s", err)
	}
	if err != nil {
		return err
	}
	type match struct {
		ID     string          `json:"id"`
		Path   string          `json:"path"`
		Status taskflow.Status `json:"status"`
	}
	matches := make([]match, 0, len(cards))
	for _, card := range cards {
		matches = append(matches, match{ID: card.ID, Path: card.RepoRel(), Status: card.Status})
	}
	return json.NewEncoder(out).Encode(matches)
}

func oneOf(value string, valid ...string) bool {
	for _, item := range valid {
		if value == item {
			return true
		}
	}
	return false
}
