package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskruntime"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

type residueWarning struct {
	Path  string `json:"path"`
	Cause string `json:"cause"`
}

func taskCleanupResidue(ctx context.Context, apply, asJSON bool, out io.Writer) error {
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	tasksDir, err := taskflow.ResolveTasksDir()
	if err != nil {
		return err
	}
	policy, err := taskflow.ActiveBoardPolicy(root)
	if err != nil {
		return err
	}
	plan, err := boardfiles.Residue(root, tasksDir, policy)
	if err != nil {
		return err
	}
	printf := func(format string, args ...any) {
		if !asJSON {
			fmt.Fprintf(out, format, args...)
		}
	}
	if !apply {
		warnings := residueWarnings(tasksDir, plan)
		printf("Preview residue cleanup:\n")
		for _, warning := range warnings {
			printf("  warning %s: %s\n", warning.Path, warning.Cause)
		}
		paths := residuePaths(tasksDir, plan)
		for _, path := range paths {
			printf("  WOULD REMOVE %s\n", path)
		}
		printf("No files changed; rerun with --residue --apply to remove selected residue.\n")
		printf("%d residue path(s).\n", len(paths))
		return residueResult(out, asJSON, false, paths, warnings, nil)
	}
	if !policy.FileRolesEnabled() {
		return residueResult(out, asJSON, true, nil, nil, errors.New("cleanup --residue --apply requires an adopted file-role board"))
	}
	if plan.Refuse != "" {
		warnings := []residueWarning{{Path: tasksDir, Cause: plan.Refuse}}
		printf("Applying residue cleanup:\n")
		printf("  warning %s: %s\n", tasksDir, plan.Refuse)
		return residueResult(out, asJSON, true, nil, warnings, errors.New("cleanup residue refused: "+plan.Refuse))
	}
	var removed []string
	var warnings []residueWarning
	svc := taskruntime.NewService(root, taskruntime.NewExecutor())
	err = svc.ProtectLock(ctx, func() error {
		if err := svc.RejectUnresolved(ctx); err != nil {
			return err
		}
		outcome, applyErr := taskstore.ApplyResidue(filepath.Join(root, tasksDir))
		warnings = residueOutcomeWarnings(tasksDir, outcome.Warnings)
		for _, rel := range outcome.Removed {
			removed = append(removed, filepath.ToSlash(filepath.Join(tasksDir, rel)))
		}
		return applyErr
	})
	printf("Applying residue cleanup:\n")
	for _, path := range removed {
		printf("  REMOVED %s\n", path)
	}
	for _, warning := range warnings {
		printf("  warning %s: %s\n", warning.Path, warning.Cause)
	}
	return residueResult(out, asJSON, true, removed, warnings, err)
}

func residuePaths(tasksDir string, plan boardfiles.ResidueList) []string {
	if plan.Refuse != "" {
		return nil
	}
	paths := make([]string, 0, len(plan.Files)+len(plan.Dirs))
	for _, rel := range plan.Files {
		paths = append(paths, filepath.ToSlash(filepath.Join(tasksDir, rel)))
	}
	for _, rel := range plan.Dirs {
		paths = append(paths, filepath.ToSlash(filepath.Join(tasksDir, rel))+"/")
	}
	return paths
}

func residueWarnings(tasksDir string, plan boardfiles.ResidueList) []residueWarning {
	out := make([]residueWarning, 0, len(plan.Warnings)+1)
	if plan.Refuse != "" {
		out = append(out, residueWarning{Path: tasksDir, Cause: plan.Refuse})
		return out
	}
	for _, warning := range plan.Warnings {
		out = append(out, residueWarning{
			Path:  filepath.ToSlash(filepath.Join(tasksDir, warning.Path)),
			Cause: warning.Cause,
		})
	}
	return out
}

func residueOutcomeWarnings(tasksDir string, warnings []taskstore.BoardWarning) []residueWarning {
	out := make([]residueWarning, 0, len(warnings))
	for _, warning := range warnings {
		out = append(out, residueWarning{
			Path:  filepath.ToSlash(filepath.Join(tasksDir, warning.Path)),
			Cause: warning.Cause,
		})
	}
	return out
}

func residueResult(out io.Writer, asJSON, apply bool, paths []string, warnings []residueWarning, cause error) error {
	if !asJSON {
		return cause
	}
	if warnings == nil {
		warnings = []residueWarning{}
	}
	if paths == nil {
		paths = []string{}
	}
	payload := map[string]any{
		"apply":     apply,
		"processed": len(paths),
		"paths":     paths,
		"warnings":  warnings,
	}
	if err := json.NewEncoder(out).Encode(payload); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}
