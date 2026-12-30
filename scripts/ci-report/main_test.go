package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReportSeparatesSubtestsAndPackages(t *testing.T) {
	const input = `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"start","Package":"q"}
{"Action":"run","Package":"q","Test":"TestA"}
{"Action":"output","Package":"q","Test":"TestA","Output":"private line"}
{"Action":"run","Package":"p","Test":"TestA/one"}
{"Action":"pause","Package":"p","Test":"TestA/one"}
{"Action":"skip","Package":"q","Test":"TestA"}
{"Action":"pass","Package":"q"}
{"Action":"cont","Package":"p","Test":"TestA/one"}
{"Action":"pass","Package":"p","Test":"TestA/one","Elapsed":0.02}
{"Action":"pass","Package":"p","Test":"TestA"}
{"Action":"pass","Package":"p"}
{"Action":"start","Package":"empty"}
{"Action":"skip","Package":"empty"}
`
	var out, log strings.Builder
	got, err := report(strings.NewReader(input), &out, &log)
	if err != nil || got != (counts{run: 3, pass: 2, skip: 1}) {
		t.Fatalf("counts=%+v err=%v", got, err)
	}
	if strings.Count(out.String(), "\n") != 6 ||
		!strings.Contains(out.String(), `"Package":"p","Test":"TestA/one","Action":"pass","Elapsed":0.02`) ||
		!strings.Contains(out.String(), `"Package":"q","Test":"TestA","Action":"skip"`) ||
		strings.Contains(out.String()+log.String(), "private line") {
		t.Fatalf("report=%s log=%s", out.String(), log.String())
	}
}

func TestFailureKeepsEvidenceAndDiagnosticsSeparate(t *testing.T) {
	const input = `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"output","Package":"p","Test":"TestA","Output":"failure detail"}
{"Action":"fail","Package":"p","Test":"TestA"}
{"Action":"fail","Package":"p"}
`
	var out, log strings.Builder
	got, err := report(strings.NewReader(input), &out, &log)
	if err != nil || got.fail != 1 || !strings.Contains(out.String(), `"Action":"fail"`) ||
		strings.Contains(out.String(), "failure detail") || !strings.Contains(log.String(), "failure detail") {
		t.Fatalf("counts=%+v err=%v report=%s log=%s", got, err, out.String(), log.String())
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestReportRejectsMissingOrBrokenEvidence(t *testing.T) {
	const start = `{"Action":"start","Package":"p"}`
	const run = `{"Action":"run","Package":"p","Test":"TestA"}`
	const pass = `{"Action":"pass","Package":"p","Test":"TestA"}`
	const end = `{"Action":"pass","Package":"p"}`
	const other = `{"Action":"start","Package":"q"}`
	const complete = start + run + pass + end
	for _, input := range []string{
		"", "{", start + end, start + run, start + pass, start + run + run,
		start + run + pass + pass, complete + "{", complete + end,
		run + pass + end, start + run + pass, start + run + other + pass + end,
		strings.Replace(complete, "TestA", "TestB", 1),
		`{"Action":"run","Test":"TestA"}`,
	} {
		if _, err := report(strings.NewReader(input), io.Discard, io.Discard); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	if _, err := report(strings.NewReader(complete), brokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("report write error = %v", err)
	}
}
