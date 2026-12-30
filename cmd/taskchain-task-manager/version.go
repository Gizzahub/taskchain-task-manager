package main

import (
	"fmt"
	"io"
	"runtime/debug"
	"strconv"

	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
)

type buildIdentity struct {
	Version  *string `json:"version"`
	Revision *string `json:"revision"`
	Modified *bool   `json:"modified"`
}

func readBuildIdentity(info *debug.BuildInfo) buildIdentity {
	var id buildIdentity
	if info == nil {
		return id
	}
	if info.Main.Version != "" {
		id.Version = &info.Main.Version
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			if setting.Value != "" {
				id.Revision = &setting.Value
			}
		case "vcs.modified":
			if setting.Value == "true" || setting.Value == "false" {
				modified := setting.Value == "true"
				id.Modified = &modified
			}
		}
	}
	return id
}

func runVersion(args []string, out, errOut io.Writer) int {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) != 0 && !asJSON {
		fmt.Fprintln(errOut, "usage: taskchain-task-manager <version|--version> [--json]")
		return 2
	}
	info, _ := debug.ReadBuildInfo()
	id := readBuildIdentity(info)
	var err error
	if asJSON {
		err = outputformat.Encode(out, id)
	} else {
		version, revision, modified := "unknown", "unknown", "unknown"
		if id.Version != nil {
			version = *id.Version
		}
		if id.Revision != nil {
			revision = *id.Revision
		}
		if id.Modified != nil {
			modified = strconv.FormatBool(*id.Modified)
		}
		_, err = fmt.Fprintf(out, "taskchain-task-manager %s revision=%s modified=%s\n", version, revision, modified)
	}
	if err != nil {
		fmt.Fprintln(errOut, "write version:", err)
		return 1
	}
	return 0
}
