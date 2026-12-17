// Package dvaqueue reads a DVA queue observation without running CI.
package dvaqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Query struct {
	Request, Profile, Head, Base, CommonDir string
}

type SupersededError struct{ Request, State string }

func (e *SupersededError) Error() string {
	return fmt.Sprintf("superseded by %s (reported state: %s)", e.Request, e.State)
}

type Result struct {
	Attempt uint64
	Status  string
}

var (
	requestPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)
	shaPattern     = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	bindingPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	attemptPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func ValidRequest(id string) bool { return requestPattern.MatchString(id) }

const outputLimit = 1 << 20

type boundedBuffer struct{ buf bytes.Buffer }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > outputLimit-b.buf.Len() {
		return 0, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

// decodeObject rejects duplicate fields and trailing data while tolerating
// additional fields owned by DVA. Callers validate every field they consume.
func decodeObject(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return errors.New("invalid response object")
	}
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return errors.New("invalid response object")
		}
		name, ok := key.(string)
		if !ok || name != strings.ToLower(name) || seen[name] {
			return errors.New("duplicate response field")
		}
		seen[name] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return errors.New("invalid response value")
		}
	}
	if tok, err = dec.Token(); err != nil || tok != json.Delim('}') {
		return errors.New("invalid response object")
	}
	if _, err = dec.Token(); err != io.EOF {
		return errors.New("trailing response data")
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errors.New("invalid response fields")
	}
	return nil
}

type showResponse struct {
	Version      int     `json:"version"`
	ExitCode     *int    `json:"exit_code"`
	Request      string  `json:"request_id"`
	Profile      string  `json:"profile"`
	Subproject   string  `json:"subproject"`
	Head         string  `json:"head"`
	Base         string  `json:"base"`
	CommonDir    string  `json:"common_dir"`
	RelPath      string  `json:"rel_path"`
	Root         string  `json:"root"`
	Top          string  `json:"top"`
	Binding      string  `json:"binding"`
	State        string  `json:"state"`
	Reason       string  `json:"reason"`
	SupersededBy string  `json:"superseded_by"`
	Attempts     *uint64 `json:"attempts"`
	Receipt      string  `json:"receipt"`
}

type resultResponse struct {
	Version   int    `json:"version"`
	Request   string `json:"request_id"`
	Binding   string `json:"binding"`
	Outcome   string `json:"outcome"`
	Attempt   uint64 `json:"attempt"`
	AttemptID string `json:"attempt_id"`
}

func run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "dva", args...)
	var out boundedBuffer
	cmd.WaitDelay = time.Second
	cmd.Stdout = &out
	// Do not forward project-specific output or paths as diagnostics.
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, errors.New("DVA queue lookup unavailable")
	}
	return out.buf.Bytes(), nil
}

// Observe only reports results bound to the same stored queue request.
func Observe(ctx context.Context, q Query) (Result, error) {
	return observe(ctx, q, run)
}

func observe(ctx context.Context, q Query, lookup func(context.Context, ...string) ([]byte, error)) (Result, error) {
	if !ValidRequest(q.Request) || q.Profile == "" || strings.ContainsAny(q.Profile, "\r\n\x00") ||
		!shaPattern.MatchString(q.Head) || !shaPattern.MatchString(q.Base) ||
		len(q.Head) != len(q.Base) || !filepath.IsAbs(q.CommonDir) || filepath.Clean(q.CommonDir) != q.CommonDir {
		return Result{}, errors.New("invalid DVA queue query")
	}
	raw, err := lookup(ctx, "ci", "queue", "show", q.Request, "--with-binding", "--json")
	if err != nil {
		return Result{}, err
	}
	var show showResponse
	if decodeObject(raw, &show) != nil || show.Version != 2 || show.ExitCode == nil || *show.ExitCode != 0 ||
		show.Request != q.Request || show.Profile != q.Profile || show.Subproject != "" ||
		show.Head != q.Head || show.Base != q.Base || show.CommonDir != q.CommonDir ||
		show.RelPath != "." || !filepath.IsAbs(show.Root) || filepath.Clean(show.Root) != show.Root ||
		show.Root != show.Top || !bindingPattern.MatchString(show.Binding) || show.Attempts == nil {
		return Result{}, errors.New("DVA queue request binding unavailable")
	}
	switch show.State {
	case "pending", "running":
		if *show.Attempts == ^uint64(0) {
			return Result{}, errors.New("invalid DVA queue attempt")
		}
		return Result{Attempt: *show.Attempts + 1, Status: "pending"}, nil
	case "pass", "fail":
	case "cancelled":
		if show.Reason != "superseded" || !ValidRequest(show.SupersededBy) || show.SupersededBy == q.Request {
			return Result{}, errors.New("DVA replacement unavailable")
		}
		state := "unknown"
		nextRaw, nextErr := lookup(ctx, "ci", "queue", "show", show.SupersededBy, "--with-binding", "--json")
		var next showResponse
		if nextErr == nil && decodeObject(nextRaw, &next) == nil && next.Version == 2 && next.ExitCode != nil && *next.ExitCode == 0 && next.Request == show.SupersededBy && next.Profile == q.Profile && next.CommonDir == q.CommonDir && next.Base == q.Base && next.RelPath == "." && next.Subproject == "" && shaPattern.MatchString(next.Head) && len(next.Head) == len(q.Head) && bindingPattern.MatchString(next.Binding) {
			switch next.State {
			case "pending", "running", "pass", "fail", "cancelled", "unknown", "skipped":
				state = next.State
			}
		}
		return Result{}, &SupersededError{Request: show.SupersededBy, State: state}
	default:
		return Result{}, errors.New("DVA queue outcome unavailable")
	}
	raw, err = lookup(ctx, "ci", "queue", "result", q.Request, "--json")
	if err != nil {
		return Result{}, err
	}
	var result resultResponse
	if decodeObject(raw, &result) != nil || result.Version != 1 || result.Request != q.Request ||
		result.Binding != show.Binding || result.Attempt == 0 || result.Attempt != *show.Attempts ||
		!attemptPattern.MatchString(result.AttemptID) || !filepath.IsAbs(show.Receipt) ||
		filepath.Base(show.Receipt) != result.AttemptID+".json" {
		return Result{}, errors.New("DVA queue result binding unavailable")
	}
	if show.State == "pass" && result.Outcome == "succeeded" {
		return Result{Attempt: result.Attempt, Status: "satisfied"}, nil
	}
	if show.State == "fail" && result.Outcome == "failed" {
		return Result{Attempt: result.Attempt, Status: "failed"}, nil
	}
	return Result{}, errors.New("DVA queue outcome mismatch")
}
