// Command ci-report filters go test -json into a JSON Lines artifact.
// Only test identities, actions and durations belong in the artifact.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type event struct {
	Package string
	Test    string
	Action  string
	Elapsed float64 `json:",omitempty"`
}

type counts struct{ run, pass, skip, fail int }

func report(input io.Reader, artifact, log io.Writer) (counts, error) {
	var totals counts
	in, out := json.NewDecoder(input), json.NewEncoder(artifact)
	// Output can be interleaved across packages. Keep a bounded tail for
	// diagnostics without exposing passing tests' output in the report.
	tails := make(map[string][]byte)
	type key struct{ pkg, test string }
	active := make(map[key]bool)
	packages := make(map[string]bool)
	for {
		var e struct {
			event
			Output string
		}
		if err := in.Decode(&e); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return totals, err
		}
		switch e.Action {
		case "start":
			if e.Package == "" || e.Test != "" || packages[e.Package] {
				return totals, fmt.Errorf("invalid package start for %q", e.Package)
			}
			packages[e.Package] = true
			continue
		case "build-output":
			fmt.Fprintf(log, "build: %q\n", e.Output)
			continue
		case "output":
			const limit = 64 << 10
			tail := append(tails[e.Package], e.Output...)
			if len(tail) > limit {
				tail = tail[len(tail)-limit:]
			}
			tails[e.Package] = tail
			continue
		case "run", "pass", "fail", "skip":
		default:
			continue
		}
		if !packages[e.Package] {
			return totals, fmt.Errorf("event outside active package %q", e.Package)
		}
		if e.Test == "" {
			if e.Action == "run" {
				return totals, errors.New("run event has no test name")
			}
			delete(packages, e.Package)
			if e.Action == "fail" {
				fmt.Fprintf(log, "failed package output: %q\n", tails[e.Package])
			}
			fmt.Fprintf(log, "package %s %s (%.3fs)\n", e.Action, e.Package, e.Elapsed)
			delete(tails, e.Package)
			continue
		}
		k := key{e.Package, e.Test}
		if (e.Action == "run") == active[k] {
			return totals, fmt.Errorf("unpaired %s event for %s %q", e.Action, e.Package, e.Test)
		}
		if err := out.Encode(e.event); err != nil {
			return totals, err
		}
		switch e.Action {
		case "run":
			active[k] = true
			totals.run++
		case "pass":
			totals.pass++
		case "skip":
			totals.skip++
		case "fail":
			totals.fail++
			fmt.Fprintf(log, "test failure output: %q\n", tails[e.Package])
		}
		if e.Action != "run" {
			delete(active, k)
			fmt.Fprintf(log, "test %s %s %q\n", e.Action, e.Package, e.Test)
		}
	}
	if totals.run == 0 || len(active) != 0 || len(packages) != 0 {
		return totals, errors.New("empty or incomplete test event stream")
	}
	return totals, nil
}

func main() {
	c, err := report(os.Stdin, os.Stdout, os.Stderr)
	summary := fmt.Sprintf("Go tests (including subtests): %d started, %d passed, %d skipped, %d failed.", c.run, c.pass, c.skip, c.fail)
	fmt.Fprintln(os.Stderr, summary)
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		f, openErr := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
		if openErr == nil {
			_, openErr = fmt.Fprintln(f, summary)
			openErr = errors.Join(openErr, f.Close())
		}
		err = errors.Join(err, openErr)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ci-report:", err)
		os.Exit(1)
	}
}
