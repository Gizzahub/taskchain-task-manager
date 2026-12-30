package boardruntime

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func TestMaintenanceReceiptPolicy(t *testing.T) {
	root := t.TempDir()
	board := filepath.Join(root, "backlog")
	if err := os.Mkdir(board, 0755); err != nil {
		t.Fatal(err)
	}
	loc, err := maintenanceLocation(root, "backlog")
	if err != nil || loc.external || loc.path != "backlog/.ce-maintenance-receipt.json" {
		t.Fatalf("legacy: %+v %v", loc, err)
	}
	if err := os.WriteFile(filepath.Join(board, ".task-manager-policy.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := maintenanceLocation(root, "backlog"); err == nil {
		t.Fatal("orphan policy accepted")
	}
	for name, p := range receiptPolicies(t) {
		if name == "legacy" {
			continue
		}
		loc, err := locationForPolicy("backlog", p)
		if err != nil || !loc.external || loc.path != "docs/board-maintenance-receipt.json" {
			t.Fatalf("%s: %+v %v", name, loc, err)
		}
		if _, err := locationForPolicy("docs", p); err == nil {
			t.Fatal("receipt inside board")
		}
	}
}

func receiptPolicies(t *testing.T) map[string]boardpolicy.Policy {
	t.Helper()
	v5, err := os.ReadFile("../boardpolicy/testdata/file-roles-v5/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	policies := map[string]boardpolicy.Policy{"legacy": boardpolicy.Default()}
	for name, raw := range map[string][]byte{"v4": []byte("schema-version: 4\nboard-policy:\n  modules: []\n  file-roles:\n    enabled: true\n    projections: []\n    guidance: [AGENTS.md]\n    templates: []\n"), "v5": v5} {
		p, err := boardpolicy.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		policies[name] = p
	}
	return policies
}

func TestMaintainAppliesReceiptForPlanBoard(t *testing.T) {
	const authority = "maintenance authority\n"
	const cardPath = "backlog/done/001-done.md"
	card := doneCard("TASK-1")
	for name, policy := range receiptPolicies(t) {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				"ce-tasks.yaml": "task-maintenance:\n  policy-path: policy.md\n",
				"policy.md":     authority,
				cardPath:        card,
			}
			want, absent := "docs/board-maintenance-receipt.json", "backlog/.ce-maintenance-receipt.json"
			if name == "legacy" {
				want, absent = absent, want
			} else {
				// Model an existing digest-bound board without invoking policy activation.
				raw, err := policy.Canonical()
				if err != nil {
					t.Fatal(err)
				}
				files["backlog/.task-manager-policy.json"] = string(raw)
				files["backlog/.task-manager-transitions.json"] = fmt.Sprintf(
					`{"schemaVersion":2,"policyDigest":"%x","records":[]}`, sha256.Sum256(raw))
			}
			root := cleanupRepo(t, files)
			head, err := revParse(t.Context(), root, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			binding := MaintenanceBinding{Identity: "fixture", Version: "1", Path: "policy.md", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(authority)))}
			entries := []MaintenanceFile{
				{Path: binding.Path, Kind: "reference", Digest: binding.Digest},
				{Path: cardPath, Kind: "card", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(card)))},
			}
			cards := []MaintenanceCard{{Identity: "TASK-1", Path: cardPath, State: "done", Priority: "P2"}}
			plan := MaintenancePlan{
				Version: 1, Board: "backlog",
				Repository: MaintenanceRepository{ID: "fixture", Branch: "source", Base: head},
				Controller: binding, Policy: binding, Rule: binding, SourceSchema: binding, TargetSchema: binding,
				Before: entries, After: entries, BeforeCards: cards, AfterCards: cards,
			}
			raw, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			writeCleanupFile(t, root, "plan.json", string(raw))
			result, err := Maintain(t.Context(), root, MaintenanceRequest{PlanFile: filepath.Join(root, "plan.json"), Apply: true})
			if errors.Is(err, ErrUnsupported) {
				t.Skip(err)
			}
			if err != nil || !result.Committed || result.ReceiptPath != want || result.PlanDigest == "" {
				t.Fatalf("apply: %+v, %v", result, err)
			}
			data, err := os.ReadFile(filepath.Join(root, want))
			if err != nil {
				t.Fatal(err)
			}
			var receipt struct {
				Plan string `json:"plan"`
			}
			if err := json.Unmarshal(data, &receipt); err != nil || receipt.Plan != result.PlanDigest {
				t.Fatalf("receipt %q does not match plan %s: %v", data, result.PlanDigest, err)
			}
			if _, err := os.Lstat(filepath.Join(root, absent)); !os.IsNotExist(err) {
				t.Fatalf("unexpected receipt at %s: %v", absent, err)
			}
		})
	}
}

func TestMaintenanceExternalExchange(t *testing.T) {
	policies := receiptPolicies(t)
	for _, mode := range []string{"v4", "v5", "legacy", "conflict", "symlink", "pending", "drift", "committed"} {
		t.Run(mode, func(t *testing.T) {
			policy, success := policies[mode]
			if !success {
				policy = policies["v5"]
			}
			location, err := locationForPolicy("tasks", policy)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			board := filepath.Join(root, "tasks")
			docs := filepath.Join(root, "docs")
			if err := os.Mkdir(board, 0755); err != nil {
				t.Fatal(err)
			}
			if mode == "symlink" {
				if err := os.Symlink(t.TempDir(), docs); err != nil {
					t.Fatal(err)
				}
			} else if mode == "conflict" || mode == "pending" {
				if err := os.Mkdir(docs, 0755); err != nil {
					t.Fatal(err)
				}
				name := externalReceipt
				if mode == "pending" {
					name = pendingName
				}
				if err := os.WriteFile(filepath.Join(docs, name), []byte("prior"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "committed" {
				TestingAfterExchange = func() error { return errors.New("interrupted") }
				t.Cleanup(func() { TestingAfterExchange = nil })
			}
			req := exchangeRequest{Root: root, Plan: MaintenancePlan{Board: "tasks"}, Receipt: []byte("receipt"), External: location.external, Files: map[string][]byte{"tasks/new.md": []byte("new")}, Precondition: func() error {
				if mode == "drift" {
					return errors.New("changed")
				}
				return nil
			}}
			result, err := exchangeBoard(req)
			if errors.Is(err, ErrUnsupported) {
				t.Skip(err)
			}
			if !success && mode != "committed" {
				if err == nil || result.Committed {
					t.Fatalf("expected refusal: %+v %v", result, err)
				}
				if _, err := os.Stat(filepath.Join(board, "new.md")); !os.IsNotExist(err) {
					t.Fatal("board modified")
				}
				if mode == "drift" {
					if _, err := os.Lstat(filepath.Join(docs, pendingName)); !os.IsNotExist(err) {
						t.Fatal("stale pending receipt")
					}
				}
				return
			}
			if !result.Committed || (mode == "committed" && !errors.Is(err, ErrCommitted)) || (mode != "committed" && err != nil) {
				t.Fatalf("%+v %v", result, err)
			}
			want, absent := filepath.Join(docs, "board-maintenance-receipt.json"), filepath.Join(board, ".ce-maintenance-receipt.json")
			if mode == "legacy" {
				want, absent = absent, want
			}
			if data, err := os.ReadFile(want); err != nil || string(data) != "receipt" {
				t.Fatalf("receipt %q %v", data, err)
			}
			if _, err := os.Lstat(absent); !os.IsNotExist(err) {
				t.Fatal("wrong receipt location")
			}
			if _, err := os.Lstat(filepath.Join(docs, pendingName)); !os.IsNotExist(err) {
				t.Fatal("left pending receipt")
			}
		})
	}
}

func TestMaintenanceReceiptPublicationConflict(t *testing.T) {
	root := t.TempDir()
	board := filepath.Join(root, "tasks")
	if err := os.Mkdir(board, 0755); err != nil {
		t.Fatal(err)
	}
	p, err := prepareReceipt(root, board, t.TempDir(), []byte("pending"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.dir.Close()
	if err := os.WriteFile(filepath.Join(root, "docs", externalReceipt), []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.publish(); err == nil {
		t.Fatal("overwrote receipt")
	}
	for name, want := range map[string]string{externalReceipt: "prior", p.name: "pending"} {
		if got, err := p.dir.ReadFile(name); err != nil || string(got) != want {
			t.Fatalf("%s %q %v", name, got, err)
		}
	}
}

func TestMaintenanceReceiptRestart(t *testing.T) {
	for _, phase := range []string{"before", "after", "linked", "conflict", "drift"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			board := filepath.Join(root, "tasks")
			if err := os.Mkdir(board, 0755); err != nil {
				t.Fatal(err)
			}
			stage, err := os.MkdirTemp(root, ".ce-board-stage-")
			if err != nil {
				t.Fatal(err)
			}
			data := []byte(`{"plan":"p"}`)
			p, err := prepareReceipt(root, board, stage, data)
			if errors.Is(err, ErrUnsupported) {
				t.Skip(err)
			}
			if err != nil {
				t.Fatal(err)
			}
			name := p.name
			if err := p.dir.Close(); err != nil {
				t.Fatal(err)
			}
			if _, _, err := recoverReceipt(root, "tasks", "wrong"); err == nil {
				t.Fatal("wrong plan matched")
			}
			if phase != "before" {
				parent, err := os.Open(root)
				if err != nil {
					t.Fatal(err)
				}
				defer parent.Close()
				if err := exchangeDirectories(int(parent.Fd()), "tasks", filepath.Base(stage)); err != nil {
					t.Fatal(err)
				}
			}
			final := filepath.Join(root, "docs", externalReceipt)
			pending := filepath.Join(root, "docs", name)
			switch phase {
			case "linked":
				if err := os.Link(pending, final); err != nil {
					t.Fatal(err)
				}
			case "conflict":
				if err := os.WriteFile(final, []byte("other"), 0600); err != nil {
					t.Fatal(err)
				}
			case "drift":
				if err := os.Rename(stage, stage+"-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(stage, 0755); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(board)
			if err != nil {
				t.Fatal(err)
			}
			path, committed, err := recoverReceipt(root, "tasks", "p")
			if phase == "conflict" || phase == "drift" {
				if err == nil || committed != (phase == "conflict") {
					t.Fatalf("committed=%v err=%v", committed, err)
				}
				if _, err := os.Lstat(pending); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err != nil || committed != (phase != "before") {
				t.Fatalf("%v %v", committed, err)
			}
			if _, err := os.Lstat(pending); !os.IsNotExist(err) {
				t.Fatal("pending left")
			}
			if !committed {
				if _, err := os.Lstat(final); !os.IsNotExist(err) {
					t.Fatal("published before exchange")
				}
				return
			}
			if after, err := os.Stat(board); err != nil || !os.SameFile(before, after) || path != stage {
				t.Fatal("replayed board exchange")
			}
			if got, err := os.ReadFile(final); err != nil || string(got) != string(data) {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
}

func TestMaintenanceReceiptDirectoryReplacement(t *testing.T) {
	for _, phase := range []string{"before-exchange", "before-link", "after-link", "symlink"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			board := filepath.Join(root, "tasks")
			docs := filepath.Join(root, "docs")
			moved := filepath.Join(root, "moved")
			if err := os.Mkdir(board, 0755); err != nil {
				t.Fatal(err)
			}
			replace := func() error {
				if err := os.Rename(docs, moved); err != nil {
					return err
				}
				if phase == "symlink" {
					return os.Symlink(moved, docs)
				}
				return os.Mkdir(docs, 0755)
			}
			if phase == "before-link" || phase == "symlink" {
				p, err := prepareReceipt(root, board, t.TempDir(), []byte("receipt"))
				if errors.Is(err, ErrUnsupported) {
					t.Skip(err)
				}
				if err != nil {
					t.Fatal(err)
				}
				defer p.dir.Close()
				if err := replace(); err != nil {
					t.Fatal(err)
				}
				if err := p.publish(); err == nil {
					t.Fatal("published into detached directory")
				}
				if _, err := os.Lstat(filepath.Join(moved, p.name)); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(filepath.Join(moved, externalReceipt)); !os.IsNotExist(err) {
					t.Fatal("unexpected detached publication")
				}
				return
			}
			pre := func() error { return nil }
			if phase == "before-exchange" {
				pre = replace
			} else {
				TestingAfterExchange = replace
				t.Cleanup(func() { TestingAfterExchange = nil })
			}
			original, err := os.Stat(board)
			if err != nil {
				t.Fatal(err)
			}
			result, err := exchangeBoard(exchangeRequest{Root: root, Plan: MaintenancePlan{Board: "tasks"}, Receipt: []byte("receipt"), External: true, Precondition: pre})
			if errors.Is(err, ErrUnsupported) {
				t.Skip(err)
			}
			committed := phase == "after-link"
			if err == nil || result.Committed != committed || errors.Is(err, ErrCommitted) != committed {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			current, err := os.Stat(board)
			if err != nil || os.SameFile(original, current) == committed {
				t.Fatalf("unexpected board identity: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(docs, externalReceipt)); !os.IsNotExist(err) {
				t.Fatal("unexpected replacement receipt")
			}
		})
	}
}
