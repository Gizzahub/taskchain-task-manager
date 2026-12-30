package taskflow

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// BoardUnavailable marks a policy or file-role scan failure. Card findings
// stay ordinary errors. The validate command exits 2 when the error
// implements this exit code.
type BoardUnavailable struct{ Err error }

func (e *BoardUnavailable) Error() string {
	if e == nil || e.Err == nil {
		return "task board unavailable"
	}
	return e.Err.Error()
}

func (e *BoardUnavailable) Unwrap() error { return e.Err }

func (e *BoardUnavailable) ExitCode() int { return 2 }

// validateAllWithPolicy uses the same card validation rules with the
// authority-bound file-role reader. It is intentionally internal: policy
// resolution stays at the command/gate boundary. Structure findings come
// from boardfiles.Scan and stay separate from card verdicts and their totals.
func validateAllWithPolicy(ctx context.Context, root, tasksDir string, policy boardpolicy.Policy, tree *CriterionTree, checks ...cardCheck) (results, structure []ValidationResult, citations Citations, err error) {
	cards, err := findCardsInWithPolicy(root, tasksDir, true, &policy, false, false)
	if err != nil {
		return nil, nil, Citations{}, err
	}
	results, citations, err = validateCardsIn(ctx, root, tasksDir, cards, &policy, tree, checks...)
	if err != nil {
		return nil, nil, Citations{}, err
	}
	structure, err = fileRoleStructureResults(root, tasksDir, policy)
	if err != nil {
		return nil, nil, Citations{}, err
	}
	return results, structure, citations, nil
}

// fileRoleStructureResults turns the existing boardfiles.Scan findings into
// validate warnings. A disabled policy adds nothing. This function does not
// classify paths itself.
func fileRoleStructureResults(root, tasksDir string, policy boardpolicy.Policy) ([]ValidationResult, error) {
	if !policy.FileRolesEnabled() {
		return nil, nil
	}
	scan, err := boardfiles.Scan(root, tasksDir, policy)
	if err != nil {
		return nil, fmt.Errorf("scan task-board file roles: %w", err)
	}
	results := make([]ValidationResult, 0, len(scan.Findings))
	for _, finding := range scan.Findings {
		result := ValidationResult{Path: pathJoin(tasksDir, finding.Path)}
		result.addWarning("structure", finding.Detail)
		results = append(results, result)
	}
	return addResidueValidation(root, tasksDir, policy, results)
}

// RenderValidatePolicyTree validates an opted-in board with the caller-selected
// criterion tree. The caller already printed the tool stamp and tree line.
func RenderValidatePolicyTree(ctx context.Context, w io.Writer, root, tasksDir string, policy boardpolicy.Policy, tree CriterionTree) (int, error) {
	fmt.Fprintln(w, "📋 Validating all tasks...")
	fmt.Fprintln(w)
	results, structure, citations, err := validateAllWithPolicy(ctx, root, tasksDir, policy, &tree, cardCheck{skipVacuousProbe: true})
	if err != nil {
		return 0, err
	}
	return renderValidateResults(w, results, structure, citations, tree)
}

// namedStructureResults keeps scan findings for the named card or an ancestor
// of that card. A sibling finding is not part of the named path. Warnings do
// not change the card's validity.
func namedStructureResults(root, tasksDir string, policy boardpolicy.Policy, cardRels []string) ([]ValidationResult, error) {
	results, err := fileRoleStructureResults(root, tasksDir, policy)
	if err != nil || len(results) == 0 {
		return nil, err
	}
	return filterNamedStructure(results, tasksDir, cardRels), nil
}

func filterNamedStructure(results []ValidationResult, tasksDir string, cardRels []string) []ValidationResult {
	kept := make([]ValidationResult, 0, len(results))
	for _, result := range results {
		rel := structureFindingRel(tasksDir, result.Path)
		for _, cardRel := range cardRels {
			if namedStructureApplies(rel, cardRel) {
				kept = append(kept, result)
				break
			}
		}
	}
	return kept
}

func structureFindingRel(tasksDir, resultPath string) string {
	prefix := tasksDir + "/"
	if strings.HasPrefix(resultPath, prefix) {
		return strings.TrimPrefix(resultPath, prefix)
	}
	return resultPath
}

func namedStructureApplies(findingRel, cardRel string) bool {
	if findingRel == "" || cardRel == "" {
		return false
	}
	return findingRel == cardRel || strings.HasPrefix(cardRel, findingRel+"/")
}

func writeStructureWarnings(w io.Writer, results []ValidationResult) {
	for _, result := range results {
		fmt.Fprintf(w, "Validating: %s\n", result.Path)
		for _, warn := range result.Warnings {
			fmt.Fprintf(w, "  ⚠️  %s\n", warn.Message)
		}
		fmt.Fprintln(w)
	}
}
