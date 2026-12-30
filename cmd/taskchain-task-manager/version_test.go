package main

import (
	"bytes"
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
)

func TestVersionBuildIdentity(t *testing.T) {
	for _, info := range []*debug.BuildInfo{nil, {}, {Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: ""},
		{Key: "vcs.modified", Value: "invalid"},
	}}} {
		var out bytes.Buffer
		if err := outputformat.Encode(&out, readBuildIdentity(info)); err != nil {
			t.Fatal(err)
		}
		if out.String() != `{"outputVersion":1,"version":null,"revision":null,"modified":null}`+"\n" {
			t.Fatalf("unknown metadata reported as known: %s", out.String())
		}
	}
	const revision = "0123456789abcdef0123456789abcdef01234567"
	for _, modified := range []string{"true", "false"} {
		info := &debug.BuildInfo{
			Path: "private/module",
			Main: debug.Module{Version: "(devel)"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: revision},
				{Key: "vcs.modified", Value: modified},
				{Key: "-ldflags", Value: "private flags"},
			},
		}
		var out bytes.Buffer
		if err := outputformat.Encode(&out, readBuildIdentity(info)); err != nil {
			t.Fatal(err)
		}
		want := `{"outputVersion":1,"version":"(devel)","revision":"` + revision + `","modified":` + modified + "}\n"
		if out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	for _, name := range []string{"version", "--version"} {
		var out, diagnostics bytes.Buffer
		if code := run([]string{name}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 ||
			!strings.HasPrefix(out.String(), "taskchain-task-manager ") ||
			!strings.Contains(out.String(), " revision=") || !strings.Contains(out.String(), " modified=") {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostics.String())
		}
		out.Reset()
		if code := run([]string{name, "--json"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostics.String())
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil || len(doc) != 4 ||
			string(doc["outputVersion"]) != "1" || doc["version"] == nil || doc["revision"] == nil || doc["modified"] == nil {
			t.Fatalf("unexpected version JSON %q: %v", out.String(), err)
		}
		for _, args := range [][]string{{name, "--other"}, {name, "--json", "--json"}, {name, "extra"}} {
			out.Reset()
			diagnostics.Reset()
			if code := run(args, &out, &diagnostics); code != 2 || out.Len() != 0 || diagnostics.Len() == 0 {
				t.Fatalf("args=%q code=%d stdout=%q stderr=%q", args, code, out.String(), diagnostics.String())
			}
		}
		for _, args := range [][]string{{name}, {name, "--json"}} {
			diagnostics.Reset()
			if code := run(args, failingWriter{}, &diagnostics); code != 1 || diagnostics.Len() == 0 {
				t.Fatalf("args=%q code=%d stderr=%q", args, code, diagnostics.String())
			}
		}
	}
}
