package githistory

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
)

func TestPlanMigrationPinnedHistory(t *testing.T) {
	dir := historyRepo(t)
	historyCard(t, dir, "tasks/done/old.md", "---\nid: TASK-090\n---\n")
	historyCommit(t, dir)
	gitTest(t, dir, "rm", "tasks/done/old.md")
	historyCard(t, dir, "tasks/blocked/z.md", "---\nid: LEGACY-A\nrelated: [TASK-7, OUTSIDE]\n---\n")
	historyCard(t, dir, "tasks/backlog/a.md", "---\nid: LEGACY-B\ndepends-on: [LEGACY-A, LEGACY-A]\n---\n")
	historyCard(t, dir, "tasks/manual/card.md", "---\nid: TASK-007\nparent: LEGACY-B\n---\n")
	historyCard(t, dir, "tasks/_archive/old.md", "historical note\n")
	tip := historyCommit(t, dir)
	ctx := context.Background()
	history, err := Scan(ctx, dir, "tasks")
	if err != nil {
		t.Fatal(err)
	}
	historyCard(t, dir, "tasks/blocked/z.md", "not a card")
	historyCommit(t, dir)
	p, err := PlanMigration(ctx, dir, "tasks", "refs/heads/fixture", history)
	if err != nil {
		t.Fatal(err)
	}
	want := []Rename{{"tasks/blocked/z.md", "LEGACY-A", "TASK-091"}, {"tasks/backlog/a.md", "LEGACY-B", "BACKLOG-092"}}
	if p.Ref.OID != tip || p.Cards != 3 || !reflect.DeepEqual(p.Changes, want) {
		t.Fatalf("plan: %+v", p)
	}
	edges := []Reference{
		{"LEGACY-A", "related", "TASK-7", "TASK-091", "TASK-7", true, "active"},
		{"LEGACY-A", "related", "OUTSIDE", "TASK-091", "OUTSIDE", false, "unresolved"},
		{"LEGACY-B", "depends-on", "LEGACY-A", "BACKLOG-092", "TASK-091", true, "active"},
		{"LEGACY-B", "depends-on", "LEGACY-A", "BACKLOG-092", "TASK-091", true, "active"},
		{"TASK-007", "parent", "LEGACY-B", "TASK-007", "BACKLOG-092", true, "active"},
	}
	if !reflect.DeepEqual(p.References, edges) {
		t.Fatalf("edges: %+v", p.References)
	}
	if gitTest(t, dir, "status", "--porcelain") != "" {
		t.Fatal("planning modified checkout")
	}
	if _, err := PlanMigration(ctx, dir, "tasks", "HEAD", history); err == nil {
		t.Fatal("accepted uncaptured ref")
	}
}

func TestMigrationBoundaries(t *testing.T) {
	for _, ids := range [][]string{{"TASK-1", "TASK-001"}, {"SAME", "SAME"}} {
		if _, err := propose(Ref{}, nil, []migrationCard{{id: ids[0]}, {id: ids[1]}}); err == nil {
			t.Fatal("duplicate identity accepted")
		}
	}
	c := migrationCard{id: "OLD", prefix: "TASK", links: map[string][]string{"blocks": {"ISSUE-998"}}}
	p, err := propose(Ref{}, nil, []migrationCard{c})
	if err != nil || p.Changes[0].To != "TASK-999" {
		t.Fatalf("last available number: %+v %v", p, err)
	}
	if _, err := propose(Ref{}, []string{"PLAN-999"}, []migrationCard{c}); !errors.Is(err, cardid.ErrNumberSpaceFull) {
		t.Fatalf("exhaustion: %v", err)
	}
}

func TestPlanMigrationRejectsMalformedCards(t *testing.T) {
	dir := historyRepo(t)
	ctx := context.Background()
	for _, bad := range []string{"no header", "---\nid: a\nid: b\n---\n", "---\nid: 22\n---\n", "---\nid: old\nchildren: [3]\n---\n"} {
		historyCard(t, dir, "tasks/todo/card.md", bad)
		historyCommit(t, dir)
		r, err := Scan(ctx, dir, "tasks")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := PlanMigration(ctx, dir, "tasks", "refs/heads/fixture", r); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestPlanMigrationRelationKinds(t *testing.T) {
	dir := historyRepo(t)
	historyCard(t, dir, "tasks/todo/removed.md", "---\nid: RETIRED\n---\nid: BODY\n")
	historyCommit(t, dir)
	gitTest(t, dir, "rm", "tasks/todo/removed.md")
	historyCard(t, dir, "tasks/_archive/old.md", "---\nid: OLD\n---\n")
	historyCard(t, dir, "tasks/todo/current.md", `---
id: CURRENT
deferred-until: [2026-01-02, '2026-01-03', NEXT]
discovered-in: [RETIRED, OLD, "during local test", BODY, ADR-2, NEXT]
promoted-to: NEXT
blocked-on: 'external:provider'
---
`)
	historyCard(t, dir, "tasks/todo/next.md", "---\nid: NEXT\n---\n")
	historyCommit(t, dir)
	ctx := context.Background()
	r, err := Scan(ctx, dir, "tasks")
	if err != nil {
		t.Fatal(err)
	}
	p, err := PlanMigration(ctx, dir, "tasks", "refs/heads/fixture", r)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"2026-01-02": "date", "2026-01-03": "date", "NEXT": "active", "RETIRED": "history", "OLD": "archive", "during local test": "context", "BODY": "unresolved", "ADR-2": "document", "external:provider": "external"}
	if len(p.References) != 11 || len(p.Changes) != 2 {
		t.Fatalf("plan: %+v", p)
	}
	for _, e := range p.References {
		next := e.Target
		if next == "NEXT" {
			next = "TASK-002"
		}
		if e.TargetKind != want[e.Target] || e.Internal != (e.Target == "NEXT") || e.NewTarget != next || e.NewSource != "TASK-001" {
			t.Fatalf("reference: %+v", e)
		}
	}
}

func TestMigrationDeclarationBudget(t *testing.T) {
	d := declarationIndex{ids: map[string]bool{}, size: maxOutput - len("TASK-1")}
	if d.add("TASK-001") != nil || d.add("TASK-1") != nil || d.add("B") == nil || len(d.ids) != 1 {
		t.Fatal("unexpected declaration byte accounting")
	}
	d.size = 0
	for i := 0; i < 65535; i++ {
		d.ids[strconv.Itoa(i)] = true
	}
	if d.add("next") == nil || d.ids["next"] {
		t.Fatal("declaration count exceeded")
	}
}
