package taskflow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
)

// SessionWork observes current waits without acquiring a writer lock or
// publishing a new snapshot. A caller can impose a shorter startup deadline.
func SessionWork(ctx context.Context, root string) ([]Work, error) {
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	return sessionWork(ctx, root, dvaqueue.Observe)
}

func sessionWork(ctx context.Context, root string, lookup queueObserver) ([]Work, error) {
	board, err := ResolveTasksDir()
	if err != nil || !filepath.IsLocal(board) || filepath.Clean(board) != board || board == "." {
		return nil, errors.New("expected a clean relative board directory")
	}
	path := filepath.Join(root, board, ".ce", "work-view.yaml")
	if err := refuseSymlinkAncestors(root, path); err != nil {
		return nil, err
	}
	original, err := loadWorkWaits(root)
	if err != nil {
		return nil, err
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		return nil, err
	}
	// Discard stored DVA observations before selecting any work. Missed
	// deadlines, missing providers and stale attempts must all stay unknown.
	var current map[string]workWait
	if original != nil {
		current = make(map[string]workWait, len(original))
	}
	hasDVA := false
	for id, w := range original {
		if w.DVA != nil {
			w.Observation = nil
			hasDVA = true
		}
		current[id] = w
	}
	rows, err := projectWork(cards, current, time.Now())
	if err != nil {
		return nil, err
	}
	details := map[string]string{}
	if hasDVA {
		// Only the local provider's untracked state is eligible for a lookup.
		// Do not interpret a versioned snapshot supplied by a checkout as intent.
		top, topErr := ShowToplevel(ctx, root)
		canonical, rootErr := filepath.EvalSymlinks(root)
		if topErr == nil && rootErr == nil && top == canonical && ctx.Err() == nil && checkUntrackedWorkContext(ctx, root, path) == nil {
			for _, row := range rows {
				if ctx.Err() != nil {
					break
				}
				w := current[row.ID]
				// Only applyWait fills in the condition on a doing/review card.
				// Suspensions, dependency gaps and changed cards take precedence.
				if w.DVA == nil || row.State != "unknown" || row.Condition == "" {
					continue
				}
				if err := w.observe(ctx, root, cards, lookup); err == nil && ctx.Err() == nil {
					current[row.ID] = w
				} else {
					var replacement *dvaqueue.SupersededError
					if errors.As(err, &replacement) && ctx.Err() == nil {
						details[row.ID] = replacement.Error()
					}
				}
			}
			// A replacement or manual pause during the lookup supersedes this
			// observation. Re-project against the live cards, never an old claim.
			cards, _, err = LoadBoardCards(root)
			if err != nil {
				return nil, err
			}
			observed, err := loadWorkWaits(root)
			if err != nil {
				return nil, err
			}
			if !reflect.DeepEqual(original, observed) {
				return nil, errors.New("work view changed during session lookup")
			}
			if ctx.Err() != nil || checkUntrackedWorkContext(ctx, root, path) != nil {
				// Without the final check no queue result can be trusted.
				clear(details)
				for id, w := range current {
					if w.DVA != nil {
						w.Observation = nil
						current[id] = w
					}
				}
			}
			rows, err = projectWork(cards, current, time.Now())
			if err != nil {
				return nil, err
			}
		}
	}
	for i := range rows {
		if rows[i].State == "unknown" && rows[i].Detail == "missing or mismatched observation" && ctx.Err() == nil {
			if detail := details[rows[i].ID]; detail != "" {
				rows[i].Detail = detail
			}
		}
	}
	if err := attachObservations(root, rows, time.Now()); err != nil {
		markObservationError(rows)
	}
	attention := make([]Work, 0)
	for _, row := range rows {
		if len(row.Observations) > 0 || row.ObservationError != "" {
			attention = append(attention, row)
			continue
		}
		switch row.State {
		case "ready-to-resume", "waiting", "blocked", "suspended", "unknown":
			attention = append(attention, row)
		}
	}
	return attention, nil
}

var sessionTaskID = regexp.MustCompile(`^TASK-[0-9]{1,12}$`)

// RenderSessionSummary is a bounded channel into an agent's context.
// Arbitrary card text, paths, run IDs and instructions must never enter it.
func RenderSessionSummary(out io.Writer, rows []Work) error {
	var groups []string
	for _, state := range []string{"ready-to-resume", "blocked", "unknown", "waiting", "suspended"} {
		count := 0
		var ids []string
		for _, row := range rows {
			if row.State != state {
				continue
			}
			count++
			if len(ids) < 3 && sessionTaskID.MatchString(row.ID) {
				ids = append(ids, row.ID)
			}
		}
		if count == 0 {
			continue
		}
		label := fmt.Sprintf("%s=%d", state, count)
		if omitted := count - len(ids); omitted > 0 {
			ids = append(ids, fmt.Sprintf("+%d", omitted))
		}
		if len(ids) > 0 {
			label += " [" + strings.Join(ids, ", ") + "]"
		}
		groups = append(groups, label)
	}
	if len(groups) == 0 {
		return nil
	}
	_, err := fmt.Fprintln(out, "Task work: "+strings.Join(groups, "; "))
	return err
}
