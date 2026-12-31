package taskflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
)

func TestLintWithPolicyExcludesDeclaredGuidanceAndReportsUnknownFile(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "short guidance\n")
	policy := rolePolicy(t)

	report, err := LintWithPolicy(root, policy)
	if err != nil {
		t.Fatalf("LintWithPolicy() error = %v", err)
	}
	if !report.Clean {
		t.Fatalf("LintWithPolicy() unexpectedly unclean: %+v", report)
	}

	writeRoleFixture(t, root, "tasks/unowned.txt", "unowned\n")
	report, err = LintWithPolicy(root, policy)
	if err != nil {
		t.Fatalf("LintWithPolicy() unknown file error = %v", err)
	}
	if report.Clean || len(report.Structure) != 1 || report.Structure[0].Path != "tasks/unowned.txt" {
		t.Fatalf("unknown file report = %+v", report)
	}
}

func TestFindCardsWithPolicyDoesNotReadDeclaredGuidance(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "---\nid: TASK-99\ntitle: guidance\n---\n")
	cards, err := FindCardsWithPolicy(root, true, rolePolicy(t))
	if err != nil {
		t.Fatalf("FindCardsWithPolicy() error = %v", err)
	}
	if len(cards) != 1 || cards[0].ID != "TASK-1" {
		t.Fatalf("cards = %+v, want only TASK-1", cards)
	}
}

func rolePolicy(t *testing.T) boardpolicy.Policy {
	t.Helper()
	p, err := boardpolicy.Parse([]byte("schema-version: 4\nboard-policy:\n  modules: []\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: [AGENTS.md]\n    templates: []\n"))
	if err != nil {
		t.Fatalf("parse role policy: %v", err)
	}
	return p
}

func writeRoleFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.TrimPrefix(body, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileRoleStructureFailsGateAndPreflightWithoutReadingSymlink(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/AGENTS.md", "guidance")
	outside := filepath.Join(root, "outside.md")
	if err := os.WriteFile(outside, []byte("untrusted card data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "tasks", "todo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "tasks", "todo", "001-link.md")); err != nil {
		t.Fatal(err)
	}
	policy := rolePolicy(t)
	preflight, err := preflightCheckWithPolicy(root, PreflightOptions{}, policy)
	if err != nil || PreflightExitError(preflight) == nil || len(preflight.Lint.Structure) != 1 {
		t.Fatalf("preflight=%+v err=%v", preflight, err)
	}
	t.Chdir(root)
	gate := runGateWithPolicy(context.Background(), io.Discard, true, policy)
	if gate.Status != "not-ready" || gate.Summary != GateSummaryLint || gate.FailedStep != GateStepLint {
		t.Fatalf("gate=%+v", gate)
	}
	if len(gate.Steps) != 2 || gate.Steps[0].Status != "skipped" {
		t.Fatalf("gate did not report safe validation skip: %+v", gate)
	}
}

func TestFileRoleValidationIgnoresGuidanceAndKeepsModuleCards(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/AGENTS.md", "---\nid: TASK-99\n---\n")
	writeRoleFixture(t, root, "tasks/backend/todo/auth/001-work.md", "---\nid: TASK-1\ntitle: work\n---\n")
	p, err := boardpolicy.Parse([]byte("schema-version: 4\nboard-policy:\n  modules: [backend]\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: [AGENTS.md]\n    templates: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := LintWithPolicy(root, p)
	if err != nil || !report.Clean {
		t.Fatalf("lint=%+v err=%v", report, err)
	}
	if len(report.Dirs) != 1 || report.Dirs[0].Kind != LintDirDeclared {
		t.Fatalf("module census=%+v", report.Dirs)
	}
	results, structure, _, err := validateAllWithPolicy(context.Background(), root, "tasks", p, nil)
	if err != nil || len(structure) != 0 || len(results) != 1 || results[0].Path != "tasks/backend/todo/auth/001-work.md" {
		t.Fatalf("results=%+v structure=%+v err=%v", results, structure, err)
	}
}

func TestActiveBoardPolicyDoesNotTreatOrphanPolicyAsDefault(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/.task-manager-policy.json", "{}")
	if _, err := ActiveBoardPolicy(root); err == nil {
		t.Fatal("orphan policy silently became default")
	}
}

func TestFileRoleReadinessJSONAndMissingBoard(t *testing.T) {
	const guide = "approved guidance\n"
	for name, policy := range map[string]boardpolicy.Policy{"v4": rolePolicy(t), "v5": rolePolicyV5(t, guide)} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			t.Setenv("TASKS_DIR", "tasks")
			writeRoleFixture(t, root, "tasks/AGENTS.md", guide)
			writeRoleFixture(t, root, "tasks/unowned.txt", "unexpected\n")
			lint, err := LintWithPolicy(root, policy)
			if err != nil {
				t.Fatal(err)
			}
			preflight, err := preflightCheckWithPolicy(root, PreflightOptions{}, policy)
			if err != nil || preflight.Verdict != PreflightBlocked {
				t.Fatalf("preflight=%+v err=%v", preflight, err)
			}
			var direct, nested strings.Builder
			if err := RenderLintJSON(&direct, lint); err != nil {
				t.Fatal(err)
			}
			if err := RenderPreflightJSON(&nested, preflight); err != nil {
				t.Fatal(err)
			}
			var report map[string]any
			var envelope struct {
				Strays map[string]any `json:"strays"`
			}
			if err := json.Unmarshal([]byte(direct.String()), &report); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(nested.String()), &envelope); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(report, envelope.Strays) {
				t.Fatalf("lint=%v preflight.strays=%v", report, envelope.Strays)
			}
			issues, ok := report["structure"].([]any)
			if report["clean"] != false || !ok || len(issues) != 1 {
				t.Fatalf("lint JSON lost the structural finding: %v", report)
			}
			issue, _ := issues[0].(map[string]any)
			detail, _ := issue["detail"].(string)
			if issue["path"] != "tasks/unowned.txt" || detail == "" {
				t.Fatalf("structure entry=%v", issues[0])
			}
			gate := runGateWithPolicy(context.Background(), io.Discard, true, policy)
			if gate.Status != "not-ready" || gate.Summary != GateSummaryLint || gate.FailedStep != GateStepLint {
				t.Fatalf("structural finding gate=%+v", gate)
			}

			if err := os.Rename("tasks", "retained"); err != nil {
				t.Fatal(err)
			}
			if got, err := LintWithPolicy(root, policy); got != nil || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing board lint=%+v err=%v", got, err)
			}
			if got, err := preflightCheckWithPolicy(root, PreflightOptions{}, policy); got != nil || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing board preflight=%+v err=%v", got, err)
			}
			gate = runGateWithPolicy(context.Background(), io.Discard, true, policy)
			if gate.Status != "unavailable" || gate.Summary != GateSummaryUnavailable || gate.FailedStep != GateStepLint {
				t.Fatalf("missing board gate=%+v", gate)
			}
		})
	}
}

func TestCurrentBoardIntakeUsesSelectedReceipts(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "---\nid: TASK-2\ntitle: guidance\n---\n")
	writeRoleFixture(t, root, "tasks/receipts/TASK-1/002-review.md", "---\nid: TASK-3\ntitle: receipt\n---\n")
	view := currentBoardView{dir: "tasks", policy: rolePolicy(t), profile: receiptpath.Profile{Base: "section-9", Amendment: "section-11"}}
	cards, err := readIntakeView(root, view)
	if err != nil || len(cards) != 1 || cards[0].ID != "TASK-1" {
		t.Fatalf("selected: %+v %v", cards, err)
	}
	view.profile = receiptpath.Profile{}
	cards, err = readIntakeView(root, view)
	if err != nil || len(cards) != 2 {
		t.Fatalf("unselected: %+v %v", cards, err)
	}
}

func TestCurrentRoleReceiptStructure(t *testing.T) {
	root := t.TempDir()
	writeRoleFixture(t, root, "tasks/todo/001-card.md", "---\nid: TASK-1\ntitle: card\n---\n")
	writeRoleFixture(t, root, "tasks/AGENTS.md", "short guidance\n")
	writeRoleFixture(t, root, "tasks/receipts/TASK-1/review.md", "---\nid: TASK-2\ntitle: review\n---\n")
	view := currentBoardView{dir: "tasks", policy: rolePolicy(t), profile: receiptpath.Profile{Base: "section-9", Amendment: "section-11"}}
	report, err := lintCurrentBoard(root, view)
	if err != nil || !report.Clean {
		t.Fatalf("allowed receipt: %+v %v", report, err)
	}
	check, err := preflightCurrentBoard(root, PreflightOptions{}, view)
	if err != nil || len(check.Lint.Structure) != 0 {
		t.Fatalf("allowed receipt preflight: %+v %v", check, err)
	}
	view.profile.Base = "section-10"
	report, err = lintCurrentBoard(root, view)
	if err != nil || report.Clean || len(report.Structure) != 1 || report.Structure[0].Path != "tasks/receipts" {
		t.Fatalf("forbidden receipt: %+v %v", report, err)
	}
	cards, err := readIntakeView(root, view)
	if err != nil || len(cards) != 1 || cards[0].ID != "TASK-1" {
		t.Fatalf("forbidden receipt read as card: %+v %v", cards, err)
	}
	view.profile.Base = "section-9"
	if err := os.Symlink(filepath.Join(root, "tasks", "todo", "001-card.md"), filepath.Join(root, "tasks", "receipts", "TASK-1", "link.md")); err != nil {
		t.Fatal(err)
	}
	report, err = lintCurrentBoard(root, view)
	if err != nil || report.Clean || len(report.Structure) != 1 || !strings.Contains(report.Structure[0].Detail, "symlink") {
		t.Fatalf("unsafe receipt: %+v %v", report, err)
	}
}
