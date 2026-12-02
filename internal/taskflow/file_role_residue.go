package taskflow

import (
	"path/filepath"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// ResidueCleanupCommand is the product invocation lint and validate recommend.
// They stay read-only; the command itself performs the deletion.
const ResidueCleanupCommand = "taskchain-task-manager task cleanup --residue"

func addResidueLint(root, tasksDir string, policy boardpolicy.Policy, report *LintReport) error {
	if report == nil || !policy.FileRolesEnabled() {
		return nil
	}
	residue, err := boardfiles.Residue(root, tasksDir, policy)
	if err != nil {
		return err
	}
	gitkeep := map[string]bool{}
	for _, rel := range residue.Files {
		gitkeep[filepath.ToSlash(filepath.Join(tasksDir, rel))] = true
	}
	for i := range report.Structure {
		if gitkeep[report.Structure[i].Path] {
			report.Structure[i].Detail += "; " + ResidueCleanupCommand
		}
	}
	for _, rel := range residue.Dirs {
		report.Warnings = append(report.Warnings, LintWarning{
			Kind:   "local-residue",
			Detail: filepath.ToSlash(filepath.Join(tasksDir, rel)) + ": empty directory; " + ResidueCleanupCommand,
		})
	}
	if residue.Refuse != "" {
		report.Warnings = append(report.Warnings, LintWarning{Kind: "local-residue", Detail: residue.Refuse})
	}
	return nil
}

func addResidueValidation(root, tasksDir string, policy boardpolicy.Policy, results []ValidationResult) ([]ValidationResult, error) {
	if !policy.FileRolesEnabled() {
		return results, nil
	}
	residue, err := boardfiles.Residue(root, tasksDir, policy)
	if err != nil {
		return nil, err
	}
	gitkeep := map[string]bool{}
	for _, rel := range residue.Files {
		gitkeep[filepath.ToSlash(filepath.Join(tasksDir, rel))] = true
	}
	for i := range results {
		if !gitkeep[results[i].Path] {
			continue
		}
		for j := range results[i].Warnings {
			if results[i].Warnings[j].Field == "structure" {
				results[i].Warnings[j].Message += "; " + ResidueCleanupCommand
			}
		}
	}
	for _, rel := range residue.Dirs {
		result := ValidationResult{Path: filepath.ToSlash(filepath.Join(tasksDir, rel))}
		result.addWarning("local-residue", "empty directory; "+ResidueCleanupCommand)
		results = append(results, result)
	}
	if residue.Refuse != "" {
		result := ValidationResult{Path: filepath.ToSlash(tasksDir)}
		result.addWarning("local-residue", residue.Refuse)
		results = append(results, result)
	}
	return results, nil
}

func reportRecommendsResidue(report *LintReport) bool {
	if report == nil {
		return false
	}
	for _, warning := range report.Warnings {
		if warning.Kind == "local-residue" {
			return true
		}
	}
	for _, issue := range report.Structure {
		if strings.Contains(issue.Detail, ResidueCleanupCommand) {
			return true
		}
	}
	return false
}
