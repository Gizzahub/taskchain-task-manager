package taskflow

import (
	"context"
	"fmt"
	"io"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// RenderValidateAll writes the whole-board validate output. It returns the
// number of invalid cards for the caller's exit decision.
func RenderValidateAll(ctx context.Context, w io.Writer, root string) (int, error) {
	policy, err := ActiveBoardPolicy(root)
	if err != nil {
		return 0, err
	}
	if policy.FileRolesEnabled() {
		return renderValidateAllWithPolicy(ctx, w, root, tasksDirName(), policy)
	}
	return RenderValidateAllIn(ctx, w, root, tasksDirName())
}

func renderValidateAllWithPolicy(ctx context.Context, w io.Writer, root, tasksDir string, policy boardpolicy.Policy) (int, error) {
	tree := currentCriterionTree(ctx, root)
	fmt.Fprintln(w, ReferenceStamp)
	fmt.Fprintf(w, "Criterion tree: %s\n", tree.Description)
	fmt.Fprintln(w, "📋 Validating all tasks...")
	fmt.Fprintln(w)
	results, citations, err := validateAllWithPolicy(ctx, root, tasksDir, policy, &tree, cardCheck{skipVacuousProbe: true})
	if err != nil {
		return 0, err
	}
	return renderValidateResults(w, results, citations, tree)
}

// RenderValidateAllIn writes the whole-board validate output for the board
// rooted at tasksDir.
func RenderValidateAllIn(ctx context.Context, w io.Writer, root, tasksDir string) (int, error) {
	tree := currentCriterionTree(ctx, root)
	fmt.Fprintln(w, ReferenceStamp)
	fmt.Fprintf(w, "Criterion tree: %s\n", tree.Description)
	return RenderValidateAllInWithTree(ctx, w, root, tasksDir, tree)
}

// RenderValidateAllInWithTree renders whole-board validation with criterion
// admission lines and a closing admission summary.
func RenderValidateAllInWithTree(ctx context.Context, w io.Writer, root, tasksDir string, tree CriterionTree) (int, error) {
	fmt.Fprintln(w, "📋 Validating all tasks...")
	fmt.Fprintln(w)
	results, citations, err := ValidateAllInWithTree(ctx, root, tasksDir, tree)
	if err != nil {
		return 0, err
	}
	return renderValidateResults(w, results, citations, tree)
}

func renderValidateResults(w io.Writer, results []ValidationResult, citations Citations, tree CriterionTree) (int, error) {
	if len(results) == 0 {
		// An empty board ends the report after the bare notice: there are no
		// per-card verdicts to sum, so the ---, the summary, and the citation
		// counter have nothing to count and are omitted.
		fmt.Fprintln(w, "No task files found")
		return 0, nil
	}
	valid := 0
	invalid := 0
	totalAdmission := Admission{Tree: tree.Description}
	for _, result := range results {
		fmt.Fprintf(w, "Validating: %s\n", result.Path)
		if result.Admission != nil {
			fmt.Fprintln(w, result.Admission.Format())
			fmt.Fprintf(w, "  Criterion tree: %s\n", result.Admission.Tree)
			totalAdmission = totalAdmission.merge(*result.Admission)
		}
		for _, e := range result.Errors {
			fmt.Fprintf(w, "  ❌ %s\n", e.Message)
		}
		for _, warn := range result.Warnings {
			fmt.Fprintf(w, "  ⚠️  %s\n", warn.Message)
		}
		switch {
		case len(result.Errors) == 0 && len(result.Warnings) == 0:
			valid++
			fmt.Fprintln(w, "  ✅ Valid (no errors or warnings)")
		case len(result.Errors) == 0:
			valid++
			fmt.Fprintf(w, "  ⚠️  Valid with %d warning(s)\n", len(result.Warnings))
		default:
			invalid++
			fmt.Fprintf(w, "  ❌ Invalid: %d error(s), %d warning(s)\n", len(result.Errors), len(result.Warnings))
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "---")
	fmt.Fprintf(w, "Summary: %d valid, %d invalid (total: %d)\n", valid, invalid, len(results))
	fmt.Fprintln(w, totalAdmission.Format())
	fmt.Fprintf(w, "  Criterion tree: %s\n", totalAdmission.Tree)
	fmt.Fprintf(w, "Path citations: %d binding(s) examined, %d skipped as unreadable without a shell\n",
		citations.Examined, citations.Skipped)
	return invalid, nil
}
