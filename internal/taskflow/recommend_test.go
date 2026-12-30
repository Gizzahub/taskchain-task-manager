package taskflow

import (
	"bytes"
	"strings"
	"testing"
)

func TestRecommendRanksPendingAndExplainsEmpty(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/002-low.md", cardDoc("TASK-2", "Low one", "P3", "M", ""),
		"tasks/todo/001-high.md", cardDoc("TASK-1", "Bug one", "P2", "S", ""),
		"tasks/backlog/009-later.md", cardDoc("TASK-9", "Later", "P0", "XS", "status: pending\n"),
	)
	report, err := Recommend(root, RecommendOptions{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Recommendations) != 2 || report.Recommendations[0].Card.ID != "TASK-1" {
		t.Fatalf("ranking=%v", idsOf(report))
	}
	if report.Recommendations[0].Score != 53 {
		t.Fatalf("score=%d", report.Recommendations[0].Score)
	}
	var text bytes.Buffer
	RenderRecommendText(&text, report)
	if !strings.Contains(text.String(), "📋 Bug one\n   File: tasks/todo/001-high.md\n   Priority: Medium | Effort: S | Score: 53\n") {
		t.Fatalf("text=\n%s", text.String())
	}

	limited, err := Recommend(root, RecommendOptions{Limit: 1})
	if err != nil || len(limited.Recommendations) != 1 {
		t.Fatalf("limit: %v %v", limited, err)
	}
	holding, err := Recommend(root, RecommendOptions{Category: "backlog", Limit: 5})
	if err != nil || len(holding.Recommendations) != 1 || holding.Recommendations[0].Card.ID != "TASK-9" {
		t.Fatalf("category: %+v %v", holding, err)
	}
}

func TestRecommendDependencyFaultsAndEffort(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root,
		"tasks/todo/010-wait.md", cardDoc("TASK-10", "Wait", "P2", "S", "depends-on:\n  - TASK-2\n"),
		"tasks/doing/002-open.md", cardDoc("TASK-2", "Open", "P2", "S", ""),
		"tasks/todo/011-dangling.md", cardDoc("TASK-11", "Dangle", "P2", "S", "depends-on:\n  - TASK-999\n"),
		"tasks/todo/012-case.md", cardDoc("TASK-12", "Case", "P2", "S", "depends-on:\n  - task-2\n"),
		"tasks/todo/013-unknown.md", cardDoc("TASK-13", "Unknown effort", "P3", "weird", ""),
		"tasks/todo/014-large.md", cardDoc("TASK-14", "Large", "P0", "XL", ""),
		"tasks/done/003-old.md", cardDoc("TASK-3", "Old", "P2", "S", ""),
		"tasks/todo/015-ready.md", cardDoc("TASK-15", "Ready", "P3", "S", "depends-on:\n  - TASK-3\n"),
	)
	report, err := Recommend(root, RecommendOptions{MaxEffort: "S", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, rec := range report.Recommendations {
		got[rec.Card.ID] = true
	}
	if got["TASK-10"] || got["TASK-11"] || got["TASK-12"] || got["TASK-14"] {
		t.Fatalf("excluded cards were ranked: %v", got)
	}
	if !got["TASK-13"] || !got["TASK-15"] {
		t.Fatalf("ready cards missing: %v", got)
	}
	reasons := map[string]string{}
	for _, fault := range report.DependencyFaults {
		reasons[fault.ID] = fault.Reason
	}
	if reasons["TASK-11"] != "dangling-dependency" || reasons["TASK-12"] != "case-mismatch-dependency" {
		t.Fatalf("faults=%v", reasons)
	}
	if _, reported := reasons["TASK-10"]; reported {
		t.Fatal("an unmet predecessor was reported as a fault")
	}
}

func TestRecommendJSONCarriesExecTierAndDependsOn(t *testing.T) {
	root := t.TempDir()
	writeCards(t, root,
		"tasks/done/003-old.md", cardDoc("TASK-3", "Old", "P2", "S", ""),
		"tasks/todo/015-ready.md", cardDoc("TASK-15", "Ready", "P2", "S", "exec-tier: strong\ndepends-on:\n  - TASK-3\n"),
		"tasks/todo/016-plain.md", cardDoc("TASK-16", "Plain", "P3", "S", ""),
	)
	report, err := Recommend(root, RecommendOptions{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := RenderRecommendJSON(&out, report); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	compact := strings.Join(strings.Fields(got), "")
	want := `"created":"2026-10-11","exec_tier":"strong","depends_on":["TASK-3"],"acceptance_criteria"`
	if !strings.Contains(compact, want) {
		t.Fatalf("ready card lacks exec_tier/depends_on in list order:\n%s", got)
	}
	if strings.Count(got, "\"exec_tier\"") != 1 || strings.Count(got, "\"depends_on\"") != 1 {
		t.Fatalf("a card without the fields must omit them:\n%s", got)
	}
}

func TestRecommendEmptyReasons(t *testing.T) {
	missing := t.TempDir()
	report, err := Recommend(missing, RecommendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.EmptyReason != "no-pending-cards" || report.Recommendations == nil && len(report.Recommendations) != 0 {
		t.Fatalf("missing dir: %+v", report.EmptyReason)
	}
	var raw bytes.Buffer
	if err := RenderRecommendJSON(&raw, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw.String(), "\"recommendations\": []") {
		t.Fatalf("json=%s", raw.String())
	}

	empty := t.TempDir()
	if err := writeFileForTest(empty, "tasks/.keep", []byte("")); err != nil {
		t.Fatal(err)
	}
	queued, err := Recommend(empty, RecommendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if queued.EmptyReason != "no-queue-in-scope" || len(queued.MissingZones) != 5 {
		t.Fatalf("empty tree: %s %v", queued.EmptyReason, queued.MissingZones)
	}
	var text bytes.Buffer
	RenderRecommendText(&text, queued)
	if !strings.Contains(text.String(), "No pending tasks (no-queue-in-scope): tasks/todo/, tasks/doing/, tasks/review/, tasks/blocked/ and tasks/done/ do not exist") {
		t.Fatalf("text=%s", text.String())
	}
}

func TestPromotePlanSkipsArchivedRecommendations(t *testing.T) {
	for _, storage := range []string{"_archive", "archive"} {
		t.Run(storage, func(t *testing.T) {
			root := t.TempDir()
			writeCards(t, root,
				"tasks/"+storage+"/plan/001-old.md", cardDoc("PLAN-1", "Old", "P2", "S", "children: [TASK-7]\n"),
				"tasks/"+storage+"/done/008-finished.md", cardDoc("TASK-8", "Finished", "P2", "S", ""),
			)
			report, err := Recommend(root, RecommendOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if report.Plans.Promote != nil || report.EmptyReason != "plans-residual" || report.Plans.Residual != 1 {
				t.Fatalf("archived only: reason=%q plans=%+v", report.EmptyReason, report.Plans)
			}
			var out bytes.Buffer
			RenderRecommendText(&out, report)
			if !strings.Contains(out.String(), "0 live, 1 archived") || !strings.Contains(out.String(), "PLAN-1 0/1 [archived]") {
				t.Fatalf("archived recommendations: %s", out.String())
			}

			const live = "tasks/plan/002-current.md"
			writeCards(t, root, live, cardDoc("PLAN-2", "Current", "P2", "S", "children: [TASK-8, TASK-9]\n"))
			report, err = Recommend(root, RecommendOptions{})
			if err != nil {
				t.Fatal(err)
			}
			p := report.Plans.Promote
			if p == nil || p.PlanPath != live || p.ChildID != "TASK-9" || report.EmptyReason != "promote-plan-row" {
				t.Fatalf("mixed: reason=%q promote=%+v", report.EmptyReason, p)
			}
			if report.Plans.Total != 2 || report.Plans.Residual != 2 || len(report.Plans.ResidualPlans) != 2 ||
				report.Plans.ResidualPlans[1].Completed != 1 {
				t.Fatalf("lost plan history: %+v", report.Plans)
			}
			out.Reset()
			RenderBoardText(&out, nil, 0, report.Plans)
			if !strings.Contains(out.String(), "1 live, 1 archived") || !strings.Contains(out.String(), "PLAN-1 0/1 [archived]") ||
				!strings.Contains(out.String(), "PLAN-2 1/2") || strings.Count(out.String(), "[archived]") != 1 {
				t.Fatalf("mixed board: %s", out.String())
			}
		})
	}
}

func cardDoc(id, title, priority, effort, extra string) string {
	return "---\nid: " + id + "\ntitle: " + title + "\npriority: " + priority + "\neffort: " + effort + "\ncreated: 2026-10-11\n" + extra + "---\n\n## Summary\n\nWork.\n\n## Completion Criteria\n\n- [ ] <observable condition>\n"
}

func writeCards(t *testing.T, root string, pairs ...string) {
	t.Helper()
	if len(pairs)%2 != 0 {
		t.Fatal("pairs")
	}
	for i := 0; i < len(pairs); i += 2 {
		if err := writeFileForTest(root, pairs[i], []byte(pairs[i+1])); err != nil {
			t.Fatal(err)
		}
	}
}

func idsOf(report *RecommendReport) []string {
	var ids []string
	for _, rec := range report.Recommendations {
		ids = append(ids, rec.Card.ID)
	}
	return ids
}
