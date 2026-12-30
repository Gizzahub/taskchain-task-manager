package taskflow

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func batchCard(id, extra, body string) string {
	return "---\nid: " + id + "\ntitle: " + id + "\npriority: P2\neffort: S\n" + extra + "---\n\n## Summary\n\n" + body +
		"\n\n## Completion Criteria\n\n- [ ] first result\n- [ ] second result\n"
}

func batchBoard(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/001-a.md", batchCard("TASK-1", "", "Store the\nreceipt."),
		"tasks/todo/002-b.md", batchCard("TASK-2", "depends-on: [TASK-1]\n", "Reopen the receipt."),
		"tasks/todo/003-c.md", batchCard("TASK-3", "depends-on: [TASK-9]\n", "Export label."),
		"tasks/todo/004-d.md", batchCard("TASK-4", "depends-on: [TASK-5]\n", "Loop one."),
		"tasks/todo/005-e.md", batchCard("TASK-5", "depends-on: [TASK-4]\n", "Loop two."),
		"tasks/todo/006-f.md", batchCard("TASK-6", "depends-on: [TASK-404]\n", "Dangling."),
		"tasks/todo/007-x.md", batchCard("TASK-7", "", "Twin one."),
		"tasks/todo/007-y.md", batchCard("TASK-7", "", "Twin two."),
		"tasks/blocked/008-h.md", batchCard("TASK-8", "", "Waiting."),
		"tasks/done/011-k.md", batchCard("TASK-11", "", "Finished twin."),
		"tasks/todo/011-l.md", batchCard("TASK-11", "", "Open twin."),
		"tasks/todo/012-m.md", batchCard("TASK-12", "depends-on: [TASK-011]\n", "Needs a twin."),
		"tasks/done/009-i.md", batchCard("TASK-9", "", "Finished."),
		"tasks/issue/010-j.md", batchCard("ISSUE-10", "resolution: fixed\n", "Resolved."),
		"tasks/issue/013-n.md", batchCard("ISSUE-13", "disposition: blocked\n", "Held."),
		"tasks/todo/014-o.md", "---\nid: TASK-14\ntitle: No criteria\n---\n\n## Summary\n\nNothing to grade.\n",
	)
	return root
}

func inputCards(ids ...string) []BatchCard {
	var out []BatchCard
	for _, id := range ids {
		out = append(out, BatchCard{ID: id, BatchBoundary: BatchBoundary{Repository: "app", Target: "develop"}})
	}
	return out
}

func single(id string) BatchUnit { return BatchUnit{Label: "u-" + id, Cards: []string{id}} }

// pairProposal is a valid unit of two dependent cards.
func pairProposal() *BatchProposal {
	return &BatchProposal{
		Schema: BatchProposalSchema,
		Cards:  inputCards("TASK-1", "TASK-2"),
		Units: []BatchUnit{{
			Label: "receipt", Cards: []string{"TASK-1", "TASK-2"}, Acceptance: "The receipt reopens.",
			Evidence: []BatchEvidence{{"TASK-1", "Store the receipt."}, {"TASK-2", "Reopen the receipt."}},
		}},
	}
}

func residualProposal() *BatchProposal {
	return &BatchProposal{
		Schema: BatchProposalSchema,
		Residual: []ResidualSource{{
			ID: "TASK-1", BatchBoundary: BatchBoundary{Repository: "app", Target: "develop"},
			Criteria: []ResidualCriterion{{1, ResidualSatisfied, ""}, {2, ResidualAssigned, "rest"}},
		}},
		NewCards: []ResidualNewCard{{Label: "rest"}},
	}
}

func violationCodes(report *BatchCheckReport) []string {
	codes := []string{}
	for _, v := range report.Violations {
		codes = append(codes, v.Code)
	}
	sort.Strings(codes)
	return codes
}

func TestBatchCheckViolations(t *testing.T) {
	root := batchBoard(t)
	units := func(p *BatchProposal, ids ...string) {
		p.Cards, p.Units = inputCards(ids...), nil
		for _, id := range ids {
			p.Units = append(p.Units, single(id))
		}
	}
	text := "approved"
	cases := []struct {
		name string
		base func() *BatchProposal
		edit func(*BatchProposal)
		want []string
	}{
		{"valid pair", pairProposal, func(*BatchProposal) {}, nil},
		{"equal optional boundaries", pairProposal, func(p *BatchProposal) {
			for i := range p.Cards {
				permission, recovery := "approved", "revert"
				p.Cards[i].Permission, p.Cards[i].Recovery = &permission, &recovery
			}
		}, nil},
		{"mixed ID spellings", pairProposal, func(p *BatchProposal) {
			p.Cards[0].ID = "TASK-001"
			p.Units[0].Cards[1] = "TASK-002"
			p.Units[0].Evidence[0].Card = "TASK-01"
		}, nil},
		{"padded duplicate", pairProposal, func(p *BatchProposal) {
			p.Cards = append(p.Cards, inputCards("TASK-001")...)
		}, []string{"card-duplicate"}},
		{"padded placement", pairProposal, func(p *BatchProposal) {
			p.Excluded = []BatchUnplaced{{"TASK-001", "later"}}
		}, []string{"card-placed-twice"}},
		{"padded residual duplicate", residualProposal, func(p *BatchProposal) {
			second := p.Residual[0]
			second.ID = "TASK-001"
			p.Residual = append(p.Residual, second)
		}, []string{"card-duplicate"}},
		{"padded self link", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "TASK-001"}
			p.NewCards = nil
		}, []string{"criterion-target"}},
		{"separate units in order", pairProposal, func(p *BatchProposal) { units(p, "TASK-1", "TASK-2") }, nil},
		{"finished prerequisite", pairProposal, func(p *BatchProposal) { units(p, "TASK-3") }, nil},
		{"omitted card", pairProposal, func(p *BatchProposal) { p.Cards = inputCards("TASK-1", "TASK-2", "TASK-3") }, []string{"card-unplaced"}},
		{"placed twice", pairProposal, func(p *BatchProposal) { p.Excluded = []BatchUnplaced{{"TASK-1", "later"}} }, []string{"card-placed-twice"}},
		{"repeated in one unit", pairProposal, func(p *BatchProposal) { p.Units[0].Cards = []string{"TASK-1", "TASK-2", "TASK-1"} }, []string{"card-placed-twice"}},
		{"listed twice", pairProposal, func(p *BatchProposal) { p.Cards = inputCards("TASK-1", "TASK-2", "TASK-2") }, []string{"card-duplicate"}},
		{"undeclared card", pairProposal, func(p *BatchProposal) { p.Excluded = []BatchUnplaced{{"TASK-3", "later"}} }, []string{"card-undeclared"}},
		{"no reason", pairProposal, func(p *BatchProposal) {
			p.Cards = inputCards("TASK-1", "TASK-2", "TASK-3")
			p.Excluded = []BatchUnplaced{{"TASK-3", " "}}
		}, []string{"reason-missing"}},
		{"unknown card", pairProposal, func(p *BatchProposal) { units(p, "TASK-404") }, []string{"card-unknown"}},
		{"ambiguous card", pairProposal, func(p *BatchProposal) { units(p, "TASK-7") }, []string{"card-ambiguous"}},
		{"ambiguous and unknown left unresolved", pairProposal, func(p *BatchProposal) {
			units(p, "TASK-1")
			p.Cards = inputCards("TASK-1", "TASK-7", "TASK-404")
			p.Unresolved = []BatchUnplaced{{"TASK-7", "two cards"}, {"TASK-404", "no card"}}
		}, nil},
		{"finished card", pairProposal, func(p *BatchProposal) { units(p, "TASK-9") }, []string{"card-closed"}},
		{"blocked card", pairProposal, func(p *BatchProposal) { units(p, "TASK-8") }, []string{"card-blocked"}},
		{"blocked issue", pairProposal, func(p *BatchProposal) { units(p, "ISSUE-13") }, []string{"card-blocked"}},
		{"wrong unit order", pairProposal, func(p *BatchProposal) { units(p, "TASK-2", "TASK-1") }, []string{"dependency-order"}},
		{"wrong order inside a unit", pairProposal, func(p *BatchProposal) { p.Units[0].Cards = []string{"TASK-2", "TASK-1"} }, []string{"dependency-order"}},
		{"prerequisite not scheduled", pairProposal, func(p *BatchProposal) { units(p, "TASK-2") }, []string{"dependency-unscheduled"}},
		{"dangling prerequisite", pairProposal, func(p *BatchProposal) { units(p, "TASK-6") }, []string{"dependency-unknown"}},
		{"ambiguous prerequisite", pairProposal, func(p *BatchProposal) { units(p, "TASK-12") }, []string{"dependency-ambiguous"}},
		{"cycle", pairProposal, func(p *BatchProposal) { units(p, "TASK-4", "TASK-5") }, []string{"dependency-cycle"}},
		{"cycle left unresolved", pairProposal, func(p *BatchProposal) {
			units(p, "TASK-1")
			p.Cards = inputCards("TASK-1", "TASK-4", "TASK-5")
			p.Unresolved = []BatchUnplaced{{"TASK-4", "cycle"}, {"TASK-5", "cycle"}}
		}, nil},
		{"mixed repository", pairProposal, func(p *BatchProposal) { p.Cards[1].Repository = "server" }, []string{"boundary-mixed"}},
		{"mixed target", pairProposal, func(p *BatchProposal) { p.Cards[1].Target = "release" }, []string{"boundary-mixed"}},
		{"permission on one card", pairProposal, func(p *BatchProposal) { p.Cards[1].Permission = &text }, []string{"boundary-mixed"}},
		{"recovery on one card", pairProposal, func(p *BatchProposal) { p.Cards[1].Recovery = &text }, []string{"boundary-mixed"}},
		{"no target", pairProposal, func(p *BatchProposal) { units(p, "TASK-1"); p.Cards[0].Target = "" }, []string{"boundary-missing"}},
		{"no acceptance", pairProposal, func(p *BatchProposal) { p.Units[0].Acceptance = "" }, []string{"acceptance-missing"}},
		{"no evidence for one card", pairProposal, func(p *BatchProposal) { p.Units[0].Evidence = p.Units[0].Evidence[:1] }, []string{"evidence-missing"}},
		{"invented quote", pairProposal, func(p *BatchProposal) { p.Units[0].Evidence[0].Quote = "Delete it." }, []string{"evidence-not-found"}},
		{"empty quote", pairProposal, func(p *BatchProposal) { p.Units[0].Evidence[0].Quote = " " }, []string{"evidence-empty"}},
		{"quote from outside", pairProposal, func(p *BatchProposal) {
			p.Units[0].Evidence = append(p.Units[0].Evidence, BatchEvidence{"TASK-3", "Export label."})
		}, []string{"evidence-foreign"}},
		{"duplicate label", pairProposal, func(p *BatchProposal) { units(p, "TASK-1", "TASK-2"); p.Units[1].Label = p.Units[0].Label }, []string{"label-duplicate"}},
		{"empty unit without label", pairProposal, func(p *BatchProposal) { p.Units = append(p.Units, BatchUnit{}) }, []string{"label-missing", "unit-empty"}},

		{"valid residual", residualProposal, func(*BatchProposal) {}, nil},
		{"criterion omitted", residualProposal, func(p *BatchProposal) { p.Residual[0].Criteria = p.Residual[0].Criteria[1:] }, []string{"criterion-unplaced"}},
		{"criterion in two new cards", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria = append(p.Residual[0].Criteria, ResidualCriterion{2, ResidualAssigned, "more"})
			p.NewCards = append(p.NewCards, ResidualNewCard{Label: "more"})
		}, []string{"criterion-placed-twice"}},
		{"criterion out of range", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria = append(p.Residual[0].Criteria, ResidualCriterion{3, ResidualSatisfied, ""})
		}, []string{"criterion-unknown"}},
		{"undeclared new card", residualProposal, func(p *BatchProposal) { p.NewCards = nil }, []string{"criterion-target"}},
		{"unused new card", residualProposal, func(p *BatchProposal) { p.NewCards = append(p.NewCards, ResidualNewCard{Label: "spare"}) }, []string{"new-card-empty"}},
		{"linked to open card", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "TASK-2"}
			p.NewCards = nil
		}, nil},
		{"linked to finished card", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "TASK-9"}
			p.NewCards = nil
		}, []string{"criterion-target"}},
		{"linked to resolved issue", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "ISSUE-10"}
			p.NewCards = nil
		}, []string{"criterion-target"}},
		{"linked to itself", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "TASK-1"}
			p.NewCards = nil
		}, []string{"criterion-target"}},
		{"linked to missing card", residualProposal, func(p *BatchProposal) {
			p.Residual[0].Criteria[1] = ResidualCriterion{2, ResidualLinked, "TASK-404"}
			p.NewCards = nil
		}, []string{"card-unknown"}},
		{"satisfied with a target", residualProposal, func(p *BatchProposal) { p.Residual[0].Criteria[0].To = "TASK-2" }, []string{"criterion-target"}},
		{"source listed twice", residualProposal, func(p *BatchProposal) { p.Residual = append(p.Residual, p.Residual[0]) }, []string{"card-duplicate"}},
		{"source not on the board", residualProposal, func(p *BatchProposal) { p.Residual[0].ID = "TASK-404" }, []string{"card-unknown"}},
		{"source without criteria", residualProposal, func(p *BatchProposal) {
			p.Residual[0].ID, p.Residual[0].Criteria, p.NewCards = "TASK-14", nil, nil
		}, []string{"criteria-none"}},
		{"new card without label", residualProposal, func(p *BatchProposal) { p.NewCards = append(p.NewCards, ResidualNewCard{}) }, []string{"label-missing", "new-card-empty"}},
		{"two sources with shared grounds", residualProposal, func(p *BatchProposal) {
			second := p.Residual[0]
			second.ID = "TASK-2"
			p.Residual = append(p.Residual, second)
			p.NewCards[0].Acceptance = "The receipt reopens."
			p.NewCards[0].Evidence = []BatchEvidence{{"TASK-1", "second result"}, {"TASK-2", "second result"}}
		}, nil},
		{"new card label repeated", residualProposal, func(p *BatchProposal) { p.NewCards = append(p.NewCards, p.NewCards[0]) }, []string{"label-duplicate"}},
		{"two sources need shared grounds", residualProposal, func(p *BatchProposal) {
			second := p.Residual[0]
			second.ID, second.Repository = "TASK-2", "server"
			p.Residual = append(p.Residual, second)
		}, []string{"acceptance-missing", "boundary-mixed", "evidence-missing", "evidence-missing"}},
		{"several faults at once", pairProposal, func(p *BatchProposal) {
			p.Cards = inputCards("TASK-1", "TASK-2", "TASK-3")
			p.Cards[1].Repository = "server"
			p.Units[0].Cards = []string{"TASK-2", "TASK-1"}
		}, []string{"boundary-mixed", "card-unplaced", "dependency-order"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proposal := tc.base()
			tc.edit(proposal)
			report, err := CheckBatchProposal(root, proposal)
			if err != nil {
				t.Fatal(err)
			}
			want := append([]string{}, tc.want...)
			if got := violationCodes(report); !reflect.DeepEqual(got, want) {
				t.Fatalf("codes=%v want %v\n%+v", got, want, report.Violations)
			}
			if report.Valid != (len(want) == 0) {
				t.Fatalf("valid=%v with %v", report.Valid, want)
			}
		})
	}
}

func TestBatchCheckDependencyIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, follow, id, dep string
		units, want           []string
	}{
		{"prefix on scheduled card", "todo", "TASK-2", "TASK-1", []string{"TASK-1", "TASK-2"}, nil},
		{"prefix on finished card", "done", "TASK-3", "TASK-1", []string{"TASK-2"}, []string{"dependency-unscheduled"}},
		{"padded duplicate on board", "done", "TASK-001", "TASK-1", []string{"TASK-2"}, []string{"dependency-ambiguous"}},
		{"padded duplicate scheduled", "done", "TASK-001", "TASK-1", []string{"TASK-1"}, []string{"card-ambiguous"}},
		{"exact filename", "done", "TASK-3", "TASK-1-follow.md", []string{"TASK-2"}, nil},
		{"padded dependency", "todo", "TASK-3", "TASK-001", []string{"TASK-2", "TASK-1"}, []string{"dependency-order"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			second := "tasks/todo/002-b.md"
			if tc.id == "TASK-2" {
				second = "tasks/todo/TASK-1-follow.md"
			} else {
				writeCards(t, root, "tasks/"+tc.follow+"/TASK-1-follow.md", batchCard(tc.id, "", "Follow"))
			}
			writeCards(t, root,
				"tasks/todo/001-a.md", batchCard("TASK-1", "", "First"),
				second, batchCard("TASK-2", "depends-on: ["+tc.dep+"]\n", "Second"),
			)
			p := &BatchProposal{Cards: inputCards(tc.units...)}
			for _, id := range tc.units {
				p.Units = append(p.Units, single(id))
			}
			report, err := CheckBatchProposal(root, p)
			if err != nil || !reflect.DeepEqual(violationCodes(report), append([]string{}, tc.want...)) {
				t.Fatalf("report=%+v err=%v want %v", report, err, tc.want)
			}
		})
	}
}

func TestBatchCheckWhitespaceDoesNotAliasCardID(t *testing.T) {
	root := batchBoard(t)
	for _, id := range []string{" TASK-1", "TASK-1 ", " TASK-001 "} {
		p := &BatchProposal{Cards: inputCards(id), Units: []BatchUnit{single("TASK-1")}}
		if report, err := CheckBatchProposal(root, p); err != nil || report.Valid {
			t.Fatalf("unexpected result for %q: report=%+v err=%v", id, report, err)
		}
	}
}

func TestBatchCheckFullWidthIdentity(t *testing.T) {
	const id = "TASK-18446744073709551615"
	const padded = "TASK-018446744073709551615"
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/001-a.md", batchCard(id, "", "First"),
		"tasks/todo/002-b.md", batchCard("TASK-2", "depends-on: ["+padded+"]\n", "Second"),
	)
	p := &BatchProposal{Cards: inputCards(id, "TASK-2"), Units: []BatchUnit{single(id), single("TASK-2")}}
	if report, err := CheckBatchProposal(root, p); err != nil || !report.Valid {
		t.Fatalf("padded prerequisite: report=%+v err=%v", report, err)
	}
	writeCards(t, root, "tasks/todo/003-copy.md", batchCard(padded, "", "Copy"))
	report, err := CheckBatchProposal(root, p)
	if err != nil || !reflect.DeepEqual(violationCodes(report), []string{"card-ambiguous", "dependency-ambiguous"}) {
		t.Fatalf("duplicate: report=%+v err=%v", report, err)
	}
}

func TestBatchCheckDependencyShape(t *testing.T) {
	for _, tc := range []struct {
		field string
		want  []string
	}{
		{"depends-on: {broken: true}", []string{"dependency-invalid"}},
		{"depends-on: [null]", []string{"dependency-invalid"}},
		{"depends-on: [42]", []string{"dependency-invalid", "dependency-unknown"}},
		{"dependencies: [\"\"]", []string{"dependency-invalid"}},
		{"depends-on: [TASK-9, {}]", []string{"dependency-invalid", "dependency-unknown"}},
		{"depends-on: TASK-9", []string{"dependency-unknown"}},
		{"dependencies: null", nil},
		{"depends-on: []", nil},
	} {
		t.Run(tc.field, func(t *testing.T) {
			root := t.TempDir()
			writeCards(t, root, "tasks/todo/001-a.md", batchCard("TASK-1", tc.field+"\n", "First"))
			p := &BatchProposal{Cards: inputCards("TASK-1"), Units: []BatchUnit{single("TASK-1")}}
			report, err := CheckBatchProposal(root, p)
			if err != nil || !reflect.DeepEqual(violationCodes(report), append([]string{}, tc.want...)) {
				t.Fatalf("report=%+v err=%v want %v", report, err, tc.want)
			}
			p.Units = nil
			p.Unresolved = []BatchUnplaced{{"TASK-1", "check prerequisites"}}
			if report, err := CheckBatchProposal(root, p); err != nil || !report.Valid {
				t.Fatalf("unresolved card: report=%+v err=%v", report, err)
			}
		})
	}
}

func TestBatchCheckNamesEveryItemForMeaningReview(t *testing.T) {
	root := batchBoard(t)
	proposal := pairProposal()
	proposal.Residual = residualProposal().Residual
	proposal.Residual[0].Criteria[0] = ResidualCriterion{1, ResidualLinked, "TASK-3"}
	proposal.NewCards = residualProposal().NewCards
	second := ResidualSource{ID: "TASK-3", BatchBoundary: proposal.Residual[0].BatchBoundary,
		Criteria: []ResidualCriterion{{1, ResidualSatisfied, ""}, {2, ResidualLinked, "TASK-2"}}}
	proposal.Residual = append(proposal.Residual, second)
	report, err := CheckBatchProposal(root, proposal)
	if err != nil || !report.Valid {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	want := []BatchReviewUnit{
		{Kind: "unit", Label: "receipt", Cards: []string{"TASK-1", "TASK-2"}},
		{Kind: "linked", Label: "TASK-1", Cards: []string{"TASK-1", "TASK-3"}, Criterion: 1},
		{Kind: "satisfied", Label: "TASK-3", Cards: []string{"TASK-3"}, Criterion: 1},
		{Kind: "linked", Label: "TASK-3", Cards: []string{"TASK-3", "TASK-2"}, Criterion: 2},
		{Kind: "newCard", Label: "rest", Cards: []string{"TASK-1"}},
	}
	if !reflect.DeepEqual(report.ReviewUnits, want) {
		t.Fatalf("reviewUnits=%+v\nwant %+v", report.ReviewUnits, want)
	}

	proposal = pairProposal()
	proposal.Cards, proposal.Units = inputCards("TASK-1"), []BatchUnit{single("TASK-1")}
	report, err = CheckBatchProposal(root, proposal)
	if err != nil || len(report.ReviewUnits) != 0 {
		t.Fatalf("single card needs no meaning review: %+v %v", report, err)
	}
}

func TestBatchCheckLeavesBoardUnchanged(t *testing.T) {
	root := batchBoard(t)
	snapshot := func() map[string]string {
		files := map[string]string{}
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				files[path] = ""
				return nil
			}
			raw, err := os.ReadFile(path)
			files[path] = string(raw)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := snapshot()
	if _, err := CheckBatchProposal(root, pairProposal()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("the check changed the board")
	}
	if _, err := CheckBatchProposal(t.TempDir(), pairProposal()); err == nil {
		t.Fatal("a missing board must be an error, not a report")
	}
}

func TestBatchCheckRefusesPartlyUnreadableBoard(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	for rel, nonCard := range map[string]bool{
		"tasks": false, "tasks/todo": false, "tasks/todo/014-o.md": false,
		"tasks/README.md": true, "tasks/INDEX.md": true, "tasks/todo/TEMPLATE.md": true,
	} {
		t.Run(rel, func(t *testing.T) {
			root := batchBoard(t)
			path := filepath.Join(root, filepath.FromSlash(rel))
			if nonCard {
				writeCards(t, root, rel, "Catalog")
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(path, info.Mode().Perm()); err != nil {
					t.Error(err)
				}
			})
			report, err := CheckBatchProposal(root, pairProposal())
			if nonCard {
				if err != nil || !report.Valid {
					t.Fatalf("unreadable catalog: report=%+v err=%v", report, err)
				}
			} else if err == nil || report != nil {
				t.Fatalf("unreadable board: report=%+v err=%v", report, err)
			}
		})
	}
}

func TestParseBatchProposalRefusesMalformedInput(t *testing.T) {
	valid, err := json.Marshal(map[string]any{"schema": BatchProposalSchema,
		"cards": []map[string]string{{"id": "TASK-1", "repository": "app", "target": "develop"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseBatchProposal(valid); err != nil {
		t.Fatal(err)
	}
	head := `{"schema":"` + BatchProposalSchema + `",`
	for name, tc := range map[string]struct{ raw, want string }{
		"not json":        {`{"schema":`, "EOF"},
		"trailing data":   {string(valid) + `{}`, "unexpected data"},
		"unknown field":   {head + `"extra":1}`, `unknown field "extra"`},
		"misplaced field": {head + `"quote":"x","cards":[]}`, "unknown field"},
		"wrong case":      {head + `"Cards":[]}`, `unknown field "Cards"`},
		"duplicate field": {head + `"cards":[],"cards":[]}`, `duplicate field "cards"`},
		"null":            {head + `"cards":null}`, "null is not allowed"},
		"other schema":    {`{"schema":"task-batch-proposal/2","cards":[]}`, "unsupported schema"},
		"no schema":       {`{"cards":[]}`, "unsupported schema"},
		"nothing to do":   {head + `"cards":[]}`, "at least one entry"},
		"wrong type":      {head + `"cards":"TASK-1"}`, "cannot unmarshal"},
		"unknown state":   {head + `"residual":[{"id":"TASK-1","criteria":[{"index":1,"state":"maybe"}]}]}`, "unknown state"},
		"too deep":        {strings.Repeat("[", 40), "nesting exceeds"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseBatchProposal([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
		})
	}
}

func TestRenderBatchCheck(t *testing.T) {
	report, err := CheckBatchProposal(batchBoard(t), residualProposal())
	if err != nil {
		t.Fatal(err)
	}
	var text, encoded bytes.Buffer
	if err := RenderBatchCheckText(&text, report); err != nil {
		t.Fatal(err)
	}
	want := "structure: valid\nneeds meaning review: satisfied TASK-1 criterion 1 (TASK-1)\nneeds meaning review: newCard rest (TASK-1)\n"
	if text.String() != want {
		t.Fatalf("text=%q want %q", text.String(), want)
	}
	if err := RenderBatchCheckJSON(&encoded, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded.String(), `"outputVersion":1`) || !strings.Contains(encoded.String(), `"violations":[]`) {
		t.Fatalf("expected version 1 and an empty violations list: %s", encoded.String())
	}
}
