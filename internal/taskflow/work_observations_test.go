package taskflow

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
)

func TestWorkViewPinnedObservationInputs(t *testing.T) {
	root, track := workFixture(t)
	track.Mode = "non-blocking"
	base := strings.TrimSpace(gitAt(t, root, "rev-parse", track.BaseRef))
	gitAt(t, root, "switch", "sample-candidate")
	gitAt(t, root, "commit", "--allow-empty", "-m", "new candidate")
	head := strings.TrimSpace(gitAt(t, root, "rev-parse", track.HeadRef))
	if err := updateDVAWork(context.Background(), root, track, nil); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "commit", "--allow-empty", "-m", "later revision")
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := WorkView(root, cards, time.Now())
	if err != nil || len(rows) != 1 || len(rows[0].Observations) != 1 {
		t.Fatal(err, rows)
	}
	got := rows[0].Observations[0]
	if got.Head != head || got.Base != base || head == base || got.Status != "unknown" {
		t.Fatal(got)
	}
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		if err := RenderWork(&out, rows, asJSON); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), head) || !strings.Contains(out.String(), base) {
			t.Fatal(out.String())
		}
	}
}

func TestWorkViewNonblockingObservations(t *testing.T) {
	root, track := workFixture(t)
	track.Mode = "non-blocking"
	calls := 0
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		calls++
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	if err := updateDVAWork(context.Background(), root, track, lookup); err != nil {
		t.Fatal(err)
	}
	second := track
	second.Request = "20260101T123457Z-0123abcd"
	if err := updateDVAWork(context.Background(), root, second, lookup); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("tracking ran provider")
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		t.Fatal(err)
	}
	before, err := WorkView(root, cards, time.Now())
	if err != nil || len(before) != 1 || len(before[0].Observations) != 2 {
		t.Fatalf("rows=%+v err=%v", before, err)
	}
	state := before[0].State
	if err := updateDVAWork(context.Background(), root, DVAWork{Action: "refresh", Mode: "non-blocking", Card: track.Card, Request: track.Request}, lookup); err != nil {
		t.Fatal(err)
	}
	rows, err := sessionWork(context.Background(), root, func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		t.Fatal("session queried optional provider")
		return dvaqueue.Result{}, nil
	})
	if err != nil || len(rows) != 1 || rows[0].State != state || rows[0].Observations[0].Status != "satisfied" || rows[0].Observations[1].Status != "unknown" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if err := updateDVAWork(context.Background(), root, DVAWork{Action: "forget", Mode: "non-blocking", Card: track.Card, Request: track.Request}, lookup); err != nil {
		t.Fatal(err)
	}
	entries, _, err := loadObservations(root)
	if err != nil || len(entries) != 1 || entries[0].Key.Run != second.Request {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if err := updateDVAWork(context.Background(), root, DVAWork{Action: "forget", Mode: "non-blocking", Card: track.Card, Request: track.Request}, lookup); err == nil {
		t.Fatal("forgot missing observation")
	}
}
func TestWorkViewNonblockingRefusesInvalidFile(t *testing.T) {
	root, track := workFixture(t)
	track.Mode = "non-blocking"
	if err := os.Mkdir(filepath.Join(root, "tasks", ".ce"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks", ".ce", "work-observations.yaml"), []byte("version: 1\nrepository: wrong\nentries: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := updateDVAWork(context.Background(), root, track, func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{}, errors.New("unexpected")
	}); err == nil {
		t.Fatal("accepted wrong repository")
	}
}

func TestWorkViewObservationFailuresAreIsolated(t *testing.T) {
	root, track := workFixture(t)
	track.Mode = "non-blocking"
	ctx := context.Background()
	lookup := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{}, errors.New("private backend detail")
	}
	if err := updateDVAWork(ctx, root, track, lookup); err != nil {
		t.Fatal(err)
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := WorkView(root, cards, time.Now())
	if err != nil || len(rows) != 1 || len(rows[0].Observations) != 1 || rows[0].Observations[0].Reason != "never_observed" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	state := rows[0].State
	refresh := DVAWork{Action: "refresh", Mode: "non-blocking", Card: track.Card, Request: track.Request}
	if err = updateDVAWork(ctx, root, refresh, lookup); err == nil {
		t.Fatal("expected lookup failure")
	}
	rows, err = WorkView(root, cards, time.Now())
	if err != nil || rows[0].State != state || rows[0].Observations[0].Reason != "lookup_failed" || rows[0].Observations[0].ObservedAt == "" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	success := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		return dvaqueue.Result{Attempt: 1, Status: "satisfied"}, nil
	}
	if err = updateDVAWork(ctx, root, refresh, success); err != nil {
		t.Fatal(err)
	}
	rows, err = WorkView(root, cards, time.Now())
	if err != nil || rows[0].Observations[0].ExpiresAt == "" || rows[0].Observations[0].ObservedAt == "" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	rows, err = WorkView(root, cards, time.Now().Add(6*time.Minute))
	if err != nil || rows[0].Observations[0].Reason != "expired" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	track.Replace = track.Request
	if err = updateDVAWork(ctx, root, track, lookup); err == nil {
		t.Fatal("self replacement accepted")
	}
	path := filepath.Join(root, "tasks", ".ce", "work-observations.yaml")
	if err = os.WriteFile(path, []byte("bad: [\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err = WorkView(root, cards, time.Now())
	if err != nil || len(rows) != 1 || rows[0].State != state || rows[0].ObservationError == "" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	rows, err = sessionWork(ctx, root, lookup)
	if err != nil || len(rows) != 1 || rows[0].State != state || rows[0].ObservationError == "" {
		t.Fatalf("session rows=%+v err=%v", rows, err)
	}
}

func TestWorkViewMixedBlockingAndOptionalAcceptance(t *testing.T) {
	root, blocking := workFixture(t)
	ctx := context.Background()
	cardPath := filepath.Join(root, "tasks", "doing", "001-card.md")
	originalCard, err := os.ReadFile(cardPath)
	if err != nil {
		t.Fatal(err)
	}
	initial := func(_ context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		if q.Request != blocking.Request {
			t.Fatalf("unexpected initial request %q", q.Request)
		}
		return dvaqueue.Result{Attempt: 1, Status: "pending"}, nil
	}
	if err = updateDVAWork(ctx, root, blocking, initial); err != nil {
		t.Fatal(err)
	}
	first := blocking
	first.Mode = "non-blocking"
	first.Request = "20260101T123457Z-0123abcd"
	second := first
	second.Request = "20260101T123458Z-0123abcd"
	forbid := func(context.Context, dvaqueue.Query) (dvaqueue.Result, error) {
		t.Fatal("optional tracking called provider")
		return dvaqueue.Result{}, nil
	}
	for _, o := range []DVAWork{first, second} {
		if err = updateDVAWork(ctx, root, o, forbid); err != nil {
			t.Fatal(err)
		}
	}
	sidecar := filepath.Join(root, "tasks", ".ce", "work-observations.yaml")
	before, err := os.ReadFile(sidecar)
	if err != nil {
		t.Fatal(err)
	}
	if err = updateDVAWork(ctx, root, first, forbid); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(sidecar)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("duplicate submission changed sidecar")
	}
	failed := func(_ context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		if q.Request != first.Request {
			t.Fatalf("unexpected optional request %q", q.Request)
		}
		return dvaqueue.Result{}, errors.New("synthetic provider failure")
	}
	if err = updateDVAWork(ctx, root, DVAWork{Action: "refresh", Mode: "non-blocking", Card: first.Card, Request: first.Request}, failed); err == nil {
		t.Fatal("expected optional refresh failure")
	}
	card, err := os.ReadFile(cardPath)
	if err != nil || !bytes.Equal(originalCard, card) {
		t.Fatal("card bytes changed")
	}
	head := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	calls := 0
	status := "pending"
	mismatch := false
	lookup := func(_ context.Context, q dvaqueue.Query) (dvaqueue.Result, error) {
		calls++
		if q.Request != blocking.Request || q.Head != head || q.Base != head || q.Profile != blocking.Profile {
			t.Fatalf("unexpected blocking query %+v", q)
		}
		if mismatch {
			return dvaqueue.Result{}, errors.New("mismatched candidate")
		}
		return dvaqueue.Result{Attempt: 1, Status: status}, nil
	}
	check := func(want string) {
		t.Helper()
		calls = 0
		rows, e := sessionWork(ctx, root, lookup)
		if e != nil || len(rows) != 1 || rows[0].State != want || len(rows[0].Observations) != 2 || rows[0].Observations[0].Reason != "lookup_failed" || rows[0].Observations[1].Reason != "never_observed" || calls != 1 {
			t.Fatalf("want=%s calls=%d rows=%+v err=%v", want, calls, rows, e)
		}
	}
	check("waiting")
	status = "satisfied"
	mismatch = true
	check("unknown")
	mismatch = false
	check("ready-to-resume")
	card, err = os.ReadFile(cardPath)
	if err != nil || !bytes.Equal(originalCard, card) {
		t.Fatal("session changed card bytes")
	}
}
