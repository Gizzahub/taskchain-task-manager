package taskflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// work observations are local informational data and never authorize execution.
type observationSnapshot struct {
	Version    int
	Repository string
	Entries    []workWait
	Failures   map[string]time.Time `yaml:"failures,omitempty"`
}
type WorkObservation struct {
	Head       string `json:"head"`
	Base       string `json:"base"`
	Request    string `json:"request"`
	Profile    string `json:"profile"`
	Status     string `json:"status"`
	Next       string `json:"next"`
	ObservedAt string `json:"observedAt,omitempty"`
	ExpiresAt  string `json:"expiresAt,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func decodeObservations(root string, data []byte) ([]workWait, map[string]time.Time, error) {
	var doc observationSnapshot
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, nil, errors.New("multiple observation documents")
	} else if !errors.Is(err, io.EOF) {
		return nil, nil, err
	}
	repo, err := workRepository(root)
	if err != nil || doc.Version != 1 || doc.Repository != repo || doc.Entries == nil {
		return nil, nil, errors.New("invalid observation snapshot identity")
	}
	seen := map[string]bool{}
	for _, w := range doc.Entries {
		key := w.Card + "/" + w.Key.Run
		if seen[key] {
			return nil, nil, errors.New("duplicate observation")
		}
		seen[key] = true
		one, err := yaml.Marshal(workSnapshot{Version: 2, Provider: "dva/queue", Repository: repo, Waits: []workWait{w}})
		if err != nil {
			return nil, nil, err
		}
		if _, err = decodeWorkWaits(root, one); err != nil {
			return nil, nil, err
		}
	}
	for key, at := range doc.Failures {
		if !seen[key] || at.IsZero() {
			return nil, nil, errors.New("invalid observation failure")
		}
	}
	return doc.Entries, doc.Failures, nil
}
func loadObservations(root string) ([]workWait, map[string]time.Time, error) {
	path := filepath.Join(root, tasksDirName(), ".ce", "work-observations.yaml")
	if err := refuseSymlinkAncestors(root, path); err != nil {
		return nil, nil, err
	}
	raw, err := readContainedRegularLimit(root, path, 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := checkUntrackedWork(root, path); err != nil {
		return nil, nil, err
	}
	return decodeObservations(root, raw)
}
func updateNonblocking(ctx context.Context, root string, o DVAWork, read queueObserver) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	top, err := ShowToplevel(ctx, root)
	if err != nil {
		return err
	}
	if top != root {
		return errors.New("run task work from the repository root")
	}
	repo, err := workRepository(root)
	if err != nil {
		return err
	}
	board, err := ResolveTasksDir()
	if err != nil || !filepath.IsLocal(board) || filepath.Clean(board) != board || board == "." {
		return errors.New("expected a clean relative board directory")
	}
	dir := filepath.Join(root, board, ".ce")
	path := filepath.Join(dir, "work-observations.yaml")
	if err = refuseSymlinkAncestors(root, path); err != nil {
		return err
	}
	if err = checkUntrackedWork(root, path); err != nil {
		return err
	}
	if o.Action == "track-dva" {
		if err = os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	d, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	lock, err := d.Open(".")
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("work view lock: %w", err)
	}
	before, err := readContainedRegularLimit(root, path, 1<<20)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || o.Action != "track-dva") {
		return err
	}
	entries := []workWait{}
	failures := map[string]time.Time{}
	if err == nil {
		entries, failures, err = decodeObservations(root, before)
		if failures == nil {
			failures = map[string]time.Time{}
		}
		if err != nil {
			return err
		}
	}
	save := func() error {
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Card == entries[j].Card {
				return entries[i].Key.Run < entries[j].Key.Run
			}
			return entries[i].Card < entries[j].Card
		})
		data, e := yaml.Marshal(observationSnapshot{Version: 1, Repository: repo, Entries: entries, Failures: failures})
		if e != nil {
			return e
		}
		if len(data) > 1<<20 {
			return errors.New("observation snapshot too large")
		}
		if bytes.Equal(before, data) {
			return nil
		}
		if _, _, e = decodeObservations(root, data); e != nil {
			return e
		}
		if e = publishWork(d, lock, root, path, before, data); e != nil {
			return e
		}
		before = data
		return nil
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		return err
	}
	switch o.Action {
	case "track-dva":
		if o.Replace != "" {
			if o.Replace == o.Request {
				return errors.New("replacement request must differ")
			}
			found := -1
			for i, w := range entries {
				if w.Card == o.Card && w.Key.Run == o.Replace {
					found = i
					break
				}
			}
			if found < 0 {
				return errors.New("replacement observation not found")
			}
			delete(failures, o.Card+"/"+o.Replace)
			entries = append(entries[:found], entries[found+1:]...)
		}
		for _, w := range entries {
			if w.Card == o.Card && w.Key.Run == o.Request {
				if o.Replace != "" || w.DVA == nil || *w.DVA != (dvaRefs{Head: o.HeadRef, Base: o.BaseRef, Profile: o.Profile}) || w.Owner != o.Owner || w.Next != o.Next {
					return errors.New("request already bound to different parameters")
				}
				return nil
			}
		}
		tmp := map[string]workWait{}
		copy := o
		copy.Replace = ""
		if err = copy.track(ctx, root, cards, tmp); err != nil {
			return err
		}
		entries = append(entries, tmp[o.Card])
		return save()
	case "forget":
		for i, w := range entries {
			if w.Card == o.Card && w.Key.Run == o.Request {
				delete(failures, w.Card+"/"+w.Key.Run)
				entries = append(entries[:i], entries[i+1:]...)
				return save()
			}
		}
		return errors.New("no matching observation")
	case "refresh":
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Card == entries[j].Card {
				return entries[i].Key.Run < entries[j].Key.Run
			}
			return entries[i].Card < entries[j].Card
		})
		var ids []int
		for i, w := range entries {
			if (o.Card == "" || o.Card == w.Card) && (o.Request == "" || o.Request == w.Key.Run) {
				entries[i].Observation = nil
				delete(failures, w.Card+"/"+w.Key.Run)
				ids = append(ids, i)
			}
		}
		if len(ids) == 0 {
			return errors.New("no matching observation")
		}
		if err = save(); err != nil {
			return err
		}
		var problems []error
		for _, i := range ids {
			w := entries[i]
			if e := w.observe(ctx, root, cards, read); e != nil {
				problems = append(problems, errors.New("observation lookup failed"))
				failures[w.Card+"/"+w.Key.Run] = time.Now().UTC()
			}
			entries[i] = w
		}
		return errors.Join(append(problems, save())...)
	default:
		return errors.New("unknown work action")
	}
}
func attachObservations(root string, rows []Work, now time.Time) error {
	entries, failures, err := loadObservations(root)
	if err != nil {
		return err
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		return err
	}
	for _, w := range entries {
		for i := range rows {
			if rows[i].ID != w.Card {
				continue
			}
			item := WorkObservation{
				Request: w.Key.Run, Profile: w.DVA.Profile,
				Head: w.Key.Candidate, Base: w.Key.Target,
				Status: "unknown", Next: w.Next, Reason: "never_observed",
			}
			c, e := workCard(cards, w.Card)
			valid := e == nil && c.RepoRel() == w.Path && fmt.Sprintf("%x", sha256.Sum256(c.Raw)) == w.Digest
			if at, failed := failures[w.Card+"/"+w.Key.Run]; failed {
				item.Reason = "lookup_failed"
				item.ObservedAt = at.UTC().Format(time.RFC3339Nano)
			}
			if o := w.Observation; o != nil {
				if !o.Observed.IsZero() {
					item.ObservedAt = o.Observed.UTC().Format(time.RFC3339Nano)
				}
				if !o.Expires.IsZero() {
					item.ExpiresAt = o.Expires.UTC().Format(time.RFC3339Nano)
				}
				switch {
				case !valid || rows[i].Path != w.Path:
					item.Reason = "card_changed"
				case o.Key != w.Key || o.Observed.IsZero() || o.Observed.After(now) || o.Expires.IsZero():
					item.Reason = "invalid_observation"
				case !now.Before(o.Expires):
					item.Reason = "expired"
				default:
					item.Status = o.Result
					item.Reason = ""
				}
			}
			rows[i].Observations = append(rows[i].Observations, item)
		}
	}
	return nil
}

func markObservationError(rows []Work) {
	for i := range rows {
		rows[i].ObservationError = "observation data unavailable"
	}
}
