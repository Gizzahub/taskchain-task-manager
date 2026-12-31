package taskflow

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// refuseDirectFileRoleWrite rejects a board mutation that does not go through
// boardfiles.Scan. Legacy policies stay on their existing writer. The store
// writers admit the same scanner; this refusal is for the direct card writers.
func refuseDirectFileRoleWrite(root string) error {
	policy, err := ActiveBoardPolicy(root)
	if err != nil {
		return err
	}
	if !policy.FileRolesEnabled() {
		return nil
	}
	return errors.New("opted-in file-role board refuses a writer that does not use board file admission")
}

// LintActive applies the file-role scanner only when the board's active,
// authority-bound policy opted into schema 4. Older policy schemas retain the
// exact legacy lint path and output.
func LintActive(root string) (*LintReport, error) {
	return readCurrentBoard(root, func(view currentBoardView) (*LintReport, error) {
		return lintCurrentBoard(root, view)
	})
}

// LintWithPolicy runs the normal lint classification and, for an opted-in
// policy, adds the common board-file findings to the existing Structure
// envelope. It is exported for policy-bound writer and CLI callers; callers
// must obtain policy through ActiveBoardPolicy rather than parsing a policy
// file directly.
func LintWithPolicy(root string, policy boardpolicy.Policy) (*LintReport, error) {
	if !policy.FileRolesEnabled() {
		return Lint(root), nil
	}
	tasksDir, err := ResolveTasksDir()
	if err != nil {
		return nil, err
	}
	return lintCurrentBoard(root, currentBoardView{dir: tasksDir, policy: policy})
}

func lintCurrentBoard(root string, view currentBoardView) (*LintReport, error) {
	tasksDir, policy := view.dir, view.policy
	if !policy.FileRolesEnabled() {
		return Lint(root), nil
	}
	// Scan before opening candidate cards so a card-shaped symlink is reported
	// as a structure violation rather than followed by the Markdown reader.
	scan, err := boardfiles.ScanWithProfile(root, tasksDir, policy, view.profile)
	if err != nil {
		return nil, fmt.Errorf("scan task-board file roles: %w", err)
	}
	if len(scan.Findings) != 0 {
		report := &LintReport{Counts: map[LintStrayKind]int{}, Structure: make([]LintStructureIssue, 0, len(scan.Findings))}
		for _, finding := range scan.Findings {
			report.Structure = append(report.Structure, LintStructureIssue{
				Path: filepath.ToSlash(filepath.Join(tasksDir, finding.Path)), Detail: finding.Detail,
			})
		}
		if err := addResidueLint(root, tasksDir, policy, report); err != nil {
			return nil, err
		}
		return report, nil
	}
	live, err := findCardsInWithPolicy(root, tasksDir, true, &policy, view.profile.Selected(), false)
	if err != nil {
		return nil, fmt.Errorf("read live cards with file-role policy: %w", err)
	}
	all, err := findCardsInWithPolicy(root, tasksDir, false, &policy, view.profile.Selected(), false)
	if err != nil {
		return nil, fmt.Errorf("read cards with file-role policy: %w", err)
	}
	report := lintReport(root, live, all)
	for i := range report.Dirs {
		if (view.profile.Selected() && report.Dirs[i].Name == "receipts") || policy.IsModule(report.Dirs[i].Name) || policy.Parked(report.Dirs[i].Name) {
			report.Dirs[i].Kind = LintDirDeclared
		}
	}
	// Schema 4 has a complete structural classifier. The legacy directory
	// shape check would label declared modules and evidence as unknown, so it
	// is replaced rather than combined for opted-in boards.
	report.Structure = nil
	if err := addResidueLint(root, tasksDir, policy, report); err != nil {
		return nil, err
	}
	report.Clean = len(report.Strays) == 0 && len(report.Structure) == 0 &&
		len(report.IDParity) == 0
	return report, nil
}
