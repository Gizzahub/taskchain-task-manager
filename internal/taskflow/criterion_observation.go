package taskflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	MaxPytestJUnitBytes  = 16 << 20
	MaxPytestBundleBytes = 24 << 20
	maxPytestLogBytes    = 1 << 20
)

type pytestRunRequest struct {
	CriterionEvidenceTarget
	Version        int      `json:"version"`
	Tree           string   `json:"tree"`
	RunID          string   `json:"runId"`
	Argv           []string `json:"argv"`
	TimeoutSeconds int      `json:"timeoutSeconds"`
}

// PytestObservationBundle keeps the supervisor's observation and its report
// together for transport by the approved workflow.
type PytestObservationBundle struct {
	Observation json.RawMessage `json:"observation"`
	JUnit       []byte          `json:"junit,omitempty"`
}

// RunPytestCriterion executes an explicitly authorized argv in a tracked
// snapshot. The workflow supplies the request and isolates the worker.
func RunPytestCriterion(ctx context.Context, root, board string, raw []byte, logs io.Writer) (PytestObservationBundle, error) {
	if logs == nil {
		logs = io.Discard
	}
	var request pytestRunRequest
	if err := decodeCriterionJSON(raw, &request); err != nil {
		return PytestObservationBundle{}, fmt.Errorf("decode approved pytest request: %w", err)
	}
	if err := request.validate(); err != nil {
		return PytestObservationBundle{}, err
	}
	plan, err := PlanCriteria(ctx, root, board, request.Commit, request.CardID, request.Digest)
	if err != nil {
		return PytestObservationBundle{}, err
	}
	if plan.Tree != request.Tree || plan.CardID != request.CardID {
		return PytestObservationBundle{}, fmt.Errorf("approved pytest request does not match the committed tree and canonical card")
	}
	tree, err := SelectCriterionTree(ctx, root, plan.Commit)
	if err != nil {
		return PytestObservationBundle{}, err
	}
	defer tree.Cleanup(logs)
	if !tree.Selected || tree.Refusal != "" || tree.ProbeDir == "" {
		return PytestObservationBundle{}, fmt.Errorf("cannot run approved pytest request: snapshot unavailable (%s)", tree.Refusal)
	}
	report, exitCode, err := runApprovedPytest(ctx, tree.ProbeDir, request, logs)
	if err != nil {
		return PytestObservationBundle{}, err
	}
	observed := pytestObservation{
		CriterionEvidenceTarget: request.CriterionEvidenceTarget, Version: 1,
		Tree: plan.Tree, RunID: request.RunID, ExitCode: exitCode,
	}
	if len(report) != 0 {
		digest := sha256.Sum256(report)
		observed.JUnitSHA256 = hex.EncodeToString(digest[:])
	}
	if _, err := pytestCriterionStatus(observed, report); err != nil {
		return PytestObservationBundle{}, err
	}
	observation, err := json.Marshal(observed)
	if err != nil {
		return PytestObservationBundle{}, err
	}
	return PytestObservationBundle{Observation: observation, JUnit: report}, nil
}

func (request pytestRunRequest) validate() error {
	if request.Version != 1 || strings.TrimSpace(request.Repository) == "" ||
		strings.TrimSpace(request.RunID) == "" || strings.TrimSpace(request.Runner) == "" ||
		!validCriterionDigest(request.Digest) || request.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return fmt.Errorf("approved pytest request requires version 1, repository, runner, run ID, criterion digest and the worker's actual platform")
	}
	if request.TimeoutSeconds < 1 || request.TimeoutSeconds > 3600 {
		return fmt.Errorf("pytest timeoutSeconds must be between 1 and 3600")
	}
	if len(request.Argv) < 3 || !filepath.IsAbs(request.Argv[0]) || filepath.Clean(request.Argv[0]) != request.Argv[0] {
		return fmt.Errorf("approved pytest argv requires an absolute executable and --junitxml {junit}")
	}
	reportFlags := 0
	for index, arg := range request.Argv {
		switch {
		case arg == "--junitxml":
			if index+1 >= len(request.Argv) || request.Argv[index+1] != "{junit}" {
				return fmt.Errorf("approved pytest --junitxml must use {junit}")
			}
			reportFlags++
		case arg == "{junit}":
			if index == 0 || request.Argv[index-1] != "--junitxml" {
				return fmt.Errorf("{junit} must follow --junitxml")
			}
		case strings.HasPrefix(arg, "--junitxml=") || arg == "--junit-xml" || strings.HasPrefix(arg, "--junit-xml="):
			return fmt.Errorf("approved pytest argv must use --junitxml {junit} exactly once")
		}
	}
	if reportFlags != 1 {
		return fmt.Errorf("approved pytest argv must use --junitxml {junit} exactly once")
	}
	return nil
}

func runApprovedPytest(ctx context.Context, snapshot string, request pytestRunRequest, logs io.Writer) ([]byte, *int, error) {
	scratch, err := os.MkdirTemp(snapshot, ".criterion-run-")
	if err != nil {
		return nil, nil, fmt.Errorf("create pytest scratch directory: %w", err)
	}
	// Open the directory before execution so replacement of its pathname
	// cannot redirect report reads outside this worker's scratch directory.
	scratchRoot, err := os.OpenRoot(scratch)
	if err != nil {
		return nil, nil, err
	}
	defer scratchRoot.Close()
	const reportName = "pytest.xml"
	args := append([]string(nil), request.Argv[1:]...)
	for index, arg := range args {
		if arg == "{junit}" {
			args[index] = filepath.Join(scratch, reportName)
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(request.TimeoutSeconds)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, request.Argv[0], args...)
	cmd.Dir = snapshot
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + scratch, "TMPDIR=" + scratch,
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(snapshot),
	}
	processLogs := &pytestProcessLogs{writer: logs, remaining: maxPytestLogBytes}
	cmd.Stdout, cmd.Stderr = processLogs, processLogs
	cmd.WaitDelay = 2 * time.Second
	if err := configureCriterionProcess(cmd); err != nil {
		return nil, nil, err
	}
	runErr := cmd.Run()
	if runCtx.Err() != nil {
		fmt.Fprintf(logs, "pytest observation ended without a process verdict: %v\n", runCtx.Err())
		return nil, nil, nil
	}
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			return nil, nil, fmt.Errorf("execute approved pytest invocation: %w", runErr)
		}
		exitCode = exitErr.ExitCode()
		if exitCode < 0 {
			fmt.Fprintln(logs, "pytest process ended by signal")
			return nil, nil, nil
		}
	}
	report, err := readPytestReport(scratchRoot, reportName)
	return report, &exitCode, err
}

func readPytestReport(root *os.Root, name string) ([]byte, error) {
	file, err := openCriterionReport(root, name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > MaxPytestJUnitBytes {
		return nil, fmt.Errorf("pytest report must be a nonempty, bounded regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, MaxPytestJUnitBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, fmt.Errorf("pytest report size changed during collection")
	}
	return raw, nil
}

type pytestProcessLogs struct {
	writer    io.Writer
	remaining int
	truncated bool
}

func (logs *pytestProcessLogs) Write(raw []byte) (int, error) {
	if logs.truncated {
		return len(raw), nil
	}
	kept := min(len(raw), logs.remaining)
	written, err := logs.writer.Write(raw[:kept])
	logs.remaining -= written
	if err != nil {
		return written, err
	}
	if written != kept {
		return written, io.ErrShortWrite
	}
	if kept < len(raw) {
		logs.truncated = true
		if _, err := fmt.Fprintln(logs.writer, "\npytest process output truncated"); err != nil {
			return written, err
		}
	}
	return len(raw), nil
}

// DecodePytestObservationBundle unpacks a bundle delivered over the trusted
// workflow channel. The signer still checks the report digest before use.
func DecodePytestObservationBundle(raw []byte) (PytestObservationBundle, error) {
	var bundle PytestObservationBundle
	if err := decodeCriterionJSON(raw, &bundle); err != nil {
		return PytestObservationBundle{}, fmt.Errorf("decode pytest observation bundle: %w", err)
	}
	if len(bundle.Observation) == 0 || len(bundle.JUnit) > MaxPytestJUnitBytes {
		return PytestObservationBundle{}, fmt.Errorf("missing observation or oversized JUnit report")
	}
	return bundle, nil
}
