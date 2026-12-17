package taskflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
)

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
