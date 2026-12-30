package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

const reportRouteHelp = `Usage: taskchain-task-manager task report-route [--json]

Read the issue-reporting declaration in the current directory's ce-tasks.yaml.
Exit: 0 declared or undeclared, 1 unreadable or invalid declaration, 2 invalid arguments.
`

type reportRouteResult struct {
	Status        string  `json:"status"`
	Route         *string `json:"route"`
	Tracker       *string `json:"tracker"`
	ExternalWrite *string `json:"externalWrite"`
	Writer        *string `json:"writer"`
}

func taskReportRoute(args []string, out, errOut io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, reportRouteHelp)
		return 0
	}
	for _, arg := range args {
		if arg != "--json" {
			fmt.Fprintf(errOut, "Error: unknown argument %s (valid: --json, or --help/-h alone)\n", arg)
			return 2
		}
	}
	result, err := readReportRoute()
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	if len(args) > 0 {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(result)
	} else {
		_, err = io.WriteString(out, result.text())
	}
	if err != nil {
		fmt.Fprintf(errOut, "Error: write report route: %v\n", err)
		return 1
	}
	return 0
}

func readReportRoute() (reportRouteResult, error) {
	info, err := os.Lstat("ce-tasks.yaml")
	if errors.Is(err, os.ErrNotExist) {
		return reportRouteResult{Status: "undeclared"}, nil
	}
	if err != nil {
		return reportRouteResult{}, fmt.Errorf("read ce-tasks.yaml: %w", err)
	}
	if !info.Mode().IsRegular() {
		return reportRouteResult{}, errors.New("ce-tasks.yaml must be a regular file")
	}
	raw, err := os.ReadFile("ce-tasks.yaml")
	if err != nil {
		return reportRouteResult{}, err
	}
	var top map[string]yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&top); err != nil && err != io.EOF {
		return reportRouteResult{}, fmt.Errorf("decode ce-tasks.yaml: %w", err)
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return reportRouteResult{}, errors.New("expected a single ce-tasks.yaml document")
	}
	block, ok := top["issue-reporting"]
	if !ok {
		return reportRouteResult{Status: "undeclared"}, nil
	}
	result, err := parseReportRoute(block)
	if err != nil {
		return reportRouteResult{}, fmt.Errorf("ce-tasks.yaml issue-reporting: %w", err)
	}
	return result, nil
}

func parseReportRoute(block yaml.Node) (reportRouteResult, error) {
	if block.Kind != yaml.MappingNode {
		return reportRouteResult{}, errors.New("block must be a mapping")
	}
	fields := make(map[string]*yaml.Node)
	for i := 0; i < len(block.Content); i += 2 {
		key, value := block.Content[i], block.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
			return reportRouteResult{}, errors.New("expected a string key")
		}
		switch key.Value {
		case "schema-version", "route", "tracker":
		default:
			return reportRouteResult{}, fmt.Errorf("unknown key %q", key.Value)
		}
		if fields[key.Value] != nil {
			return reportRouteResult{}, fmt.Errorf("duplicate key %q", key.Value)
		}
		if value.Kind != yaml.ScalarNode || value.ShortTag() == "!!null" {
			return reportRouteResult{}, fmt.Errorf("%s must have a scalar value", key.Value)
		}
		fields[key.Value] = value
	}
	version := fields["schema-version"]
	var number int
	if version == nil || version.ShortTag() != "!!int" || version.Decode(&number) != nil || number != 1 {
		return reportRouteResult{}, errors.New("schema-version must be the integer 1")
	}
	route := fields["route"]
	if route == nil || route.ShortTag() != "!!str" || route.Value == "" {
		return reportRouteResult{}, errors.New("route is required (board|github|gitlab|none)")
	}
	result := reportRouteResult{Status: "declared", Route: &route.Value}
	tracker := fields["tracker"]
	switch route.Value {
	case "board", "none":
		if tracker != nil {
			return reportRouteResult{}, fmt.Errorf("tracker is only allowed for route github or gitlab, not %s", route.Value)
		}
		if route.Value == "board" {
			writer := "taskchain-task-manager task new issue"
			result.Writer = &writer
		}
	case "github", "gitlab":
		if tracker == nil || tracker.ShortTag() != "!!str" {
			return reportRouteResult{}, fmt.Errorf("tracker is required for route %s", route.Value)
		}
		if err := validateReportTracker(route.Value, tracker.Value); err != nil {
			return reportRouteResult{}, err
		}
		confirm := "confirm"
		result.Tracker = &tracker.Value
		result.ExternalWrite = &confirm
	default:
		return reportRouteResult{}, fmt.Errorf("route must be board|github|gitlab|none, got %q", route.Value)
	}
	return result, nil
}

func (r reportRouteResult) text() string {
	if r.Route == nil {
		return "UNDECLARED\nnext: report that ce-tasks.yaml declares no issue-reporting; do not guess a route\n"
	}
	line := "DECLARED route=" + *r.Route + "\n"
	switch *r.Route {
	case "board":
		return line + "writer: " + *r.Writer + "\n"
	case "github", "gitlab":
		return line + "tracker: " + *r.Tracker + "\nexternal-write: " + *r.ExternalWrite + "\n"
	default:
		return line + "next: report findings to the user; this repository declares no tracker\n"
	}
}
