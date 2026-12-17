package taskflow

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/dvaqueue"
	"gopkg.in/yaml.v3"
)

// DVAWork is an explicit request to maintain the local view. Neither the
// board reader nor this writer submits CI or changes the underlying task.
type DVAWork struct {
	Action, Card, Request, Profile, HeadRef, BaseRef, Owner, Next, Replace, Mode string
}

type dvaRefs struct {
	Head    string
	Base    string
	Profile string
}

func (w workWait) validDVA() bool {
	return w.DVA != nil && validWorkFields(w.DVA.Head, w.DVA.Base, w.DVA.Profile) &&
		w.Key.Source == "dva/queue/"+w.DVA.Profile && dvaqueue.ValidRequest(w.Key.Run)
}

func (r dvaRefs) revisions(ctx context.Context, root string) (string, string, error) {
	var resolved [2]string
	for i, ref := range []string{r.Head, r.Base} {
		if !strings.HasPrefix(ref, "refs/heads/") && !strings.HasPrefix(ref, "refs/remotes/") {
			return "", "", errors.New("expected a full branch or remote-tracking ref")
		}
		if _, err := gitOutput(ctx, root, "check-ref-format", ref); err != nil {
			return "", "", err
		}
		sha, err := gitOutput(ctx, root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if err != nil {
			return "", "", err
		}
		resolved[i] = sha
	}
	return resolved[0], resolved[1], nil
}

func workCard(cards []*Card, id string) (*Card, error) {
	var found *Card
	for _, c := range cards {
		if c.ID != id || kindDir(c.TasksRel) != "" {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("ambiguous card %q", id)
		}
		found = c
	}
	if found == nil || storageDir(found.TasksRel) != "" || (found.Zone != "doing" && found.Zone != "review") {
		return nil, fmt.Errorf("%q must identify a doing or review card", id)
	}
	return found, nil
}

func (o DVAWork) track(ctx context.Context, root string, cards []*Card, waits map[string]workWait) error {
	if !validWorkFields(o.Card, o.Profile, o.Owner, o.Next) || !dvaqueue.ValidRequest(o.Request) {
		return errors.New("expected card, DVA request ID, profile, owner and next action")
	}
	c, err := workCard(cards, o.Card)
	if err != nil {
		return err
	}
	refs := dvaRefs{Head: o.HeadRef, Base: o.BaseRef, Profile: o.Profile}
	old, exists := waits[o.Card]
	if exists && old.Key.Run == o.Request {
		if o.Replace != "" || *old.DVA != refs || old.Owner != o.Owner || old.Next != o.Next {
			return errors.New("request is already bound to different parameters")
		}
		// A replay must not silently adopt moved refs, edited cards or an old attempt.
		return nil
	}
	if old.Key.Run != o.Replace {
		return errors.New("current request differs from --replace")
	}
	head, base, err := refs.revisions(ctx, root)
	if err != nil {
		return err
	}
	waits[o.Card] = workWait{DVA: &refs, Card: o.Card, Path: c.RepoRel(), Digest: fmt.Sprintf("%x", sha256.Sum256(c.Raw)),
		Owner: o.Owner, Next: o.Next, Reason: "ci", Condition: "DVA " + o.Profile + " succeeds",
		Key: workKey{Source: "dva/queue/" + o.Profile, Run: o.Request, Attempt: 1, Candidate: head, Target: base}}
	return nil
}

type queueObserver func(context.Context, dvaqueue.Query) (dvaqueue.Result, error)

func (w *workWait) observe(ctx context.Context, root string, cards []*Card, read queueObserver) error {
	c, err := workCard(cards, w.Card)
	if err != nil {
		return err
	}
	if c.RepoRel() != w.Path || fmt.Sprintf("%x", sha256.Sum256(c.Raw)) != w.Digest {
		return errors.New("card changed")
	}
	common, ok := gitCommonDirContext(ctx, root)
	if !ok {
		return errors.New("Git common directory unavailable")
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return err
	}
	// Start the freshness window before querying. Check refs after the
	// provider call to catch changes that took place during the lookup.
	now := time.Now().UTC()
	result, err := read(ctx, dvaqueue.Query{Request: w.Key.Run, Profile: w.DVA.Profile, Head: w.Key.Candidate, Base: w.Key.Target, CommonDir: common})
	if err != nil {
		return err
	}
	head, base, err := w.DVA.revisions(ctx, root)
	if err != nil {
		return err
	}
	if head != w.Key.Candidate || base != w.Key.Target {
		return errors.New("candidate or target moved")
	}
	if result.Attempt < w.Key.Attempt {
		return errors.New("older queue attempt")
	}
	w.Key.Attempt = result.Attempt
	w.Observation = &workObservation{Key: w.Key, Result: result.Status, Observed: now, Expires: now.Add(5 * time.Minute)}
	return nil
}

func UpdateDVAWork(ctx context.Context, root string, o DVAWork) error {
	return updateDVAWork(ctx, root, o, dvaqueue.Observe)
}

func updateDVAWork(ctx context.Context, root string, o DVAWork, read queueObserver) error {
	if o.Mode == "non-blocking" {
		return updateNonblocking(ctx, root, o, read)
	}
	if o.Action == "refresh" && o.Request != "" && o.Mode != "non-blocking" {
		return errors.New("request filter requires non-blocking mode")
	}
	if o.Mode != "" && o.Mode != "blocking" {
		return errors.New("invalid work mode")
	}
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
	if root != top {
		return errors.New("run task work from the repository root")
	}
	repo, err := workRepository(root)
	if err != nil {
		return err
	}
	if o.Action != "track-dva" && o.Action != "refresh" && o.Action != "forget" {
		return errors.New("unknown work action")
	}
	board, err := ResolveTasksDir()
	if err != nil || !filepath.IsLocal(board) || filepath.Clean(board) == "." || filepath.Clean(board) != board || strings.EqualFold(strings.Split(board, string(filepath.Separator))[0], ".git") {
		return errors.New("expected a clean relative board directory")
	}
	dir := filepath.Join(root, board, ".ce")
	path := filepath.Join(dir, "work-view.yaml")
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
	waits := make(map[string]workWait)
	if err == nil {
		waits, err = decodeWorkWaits(root, before)
		if err != nil {
			return err
		}
		var hdr struct{ Version int }
		if yaml.Unmarshal(before, &hdr) != nil || hdr.Version != 2 {
			return errors.New("refusing to overwrite an externally managed work view")
		}
	}
	save := func() error {
		data, err := encodeDVAWork(repo, waits)
		if err != nil {
			return err
		}
		if bytes.Equal(before, data) {
			return nil
		}
		if _, err = decodeWorkWaits(root, data); err != nil {
			return err
		}
		if err = publishWork(d, lock, root, path, before, data); err != nil {
			return err
		}
		before = data
		return nil
	}
	if o.Action == "forget" {
		if !dvaqueue.ValidRequest(o.Request) || waits[o.Card].Key.Run != o.Request {
			return errors.New("no matching wait to forget")
		}
		delete(waits, o.Card)
		return save()
	}
	cards, _, err := LoadBoardCards(root)
	if err != nil {
		return err
	}
	if o.Action == "track-dva" {
		if err = o.track(ctx, root, cards, waits); err != nil {
			return err
		}
	} else if o.Card != "" && waits[o.Card].Card == "" {
		return errors.New("unknown wait")
	}
	var ids []string
	for id, w := range waits {
		if o.Card != "" && o.Card != id {
			continue
		}
		ids = append(ids, id)
		w.Observation = nil
		waits[id] = w
	}
	// Publish intent first. A lost response, failed read or interrupted
	// refresh must never leave yesterday's success as the current result.
	if err = save(); err != nil {
		return err
	}
	sort.Strings(ids)
	var problems []error
	for _, id := range ids {
		if err = ctx.Err(); err != nil {
			problems = append(problems, err)
			break
		}
		w := waits[id]
		if e := w.observe(ctx, root, cards, read); e != nil {
			problems = append(problems, fmt.Errorf("%s: %w", id, e))
		}
		waits[id] = w
	}
	return errors.Join(append(problems, save())...)
}

func encodeDVAWork(repo string, waits map[string]workWait) ([]byte, error) {
	doc := workSnapshot{Version: 2, Provider: "dva/queue", Repository: repo, Waits: make([]workWait, 0, len(waits))}
	for _, w := range waits {
		doc.Waits = append(doc.Waits, w)
	}
	sort.Slice(doc.Waits, func(i, j int) bool { return doc.Waits[i].Card < doc.Waits[j].Card })
	data, err := yaml.Marshal(doc)
	if len(data) > 1<<20 {
		return nil, errors.New("work view exceeds 1 MiB")
	}
	return data, err
}

// The queue read can take long enough for the worktree's index to change.
// Recheck at each publication, even if the file's bytes are unchanged.
func checkUntrackedWork(root, path string) error {
	return checkUntrackedWorkContext(context.Background(), root, path)
}

func checkUntrackedWorkContext(parent context.Context, root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	tracked, err := gitOutput(ctx, root, "--literal-pathspecs", "ls-files", "--", rel)
	if err != nil {
		return err
	}
	if tracked != "" {
		return errors.New("refusing to modify a tracked work view")
	}
	return nil
}

func publishWork(d *os.Root, lock *os.File, root, path string, before, data []byte) error {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmp := fmt.Sprintf(".work-%x", nonce)
	f, err := d.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer d.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	current, err := readContainedRegularLimit(root, path, 1<<20)
	if err != nil && !(before == nil && errors.Is(err, os.ErrNotExist)) {
		return err
	}
	if (current == nil) != (before == nil) || !bytes.Equal(current, before) {
		return errors.New("work view changed concurrently")
	}
	held, err := lock.Stat()
	if err != nil {
		return err
	}
	live, err := os.Lstat(filepath.Dir(path))
	if err != nil || !os.SameFile(held, live) {
		return errors.New("work view directory replaced")
	}
	if err = checkUntrackedWork(root, path); err != nil {
		return err
	}
	if err = d.Rename(tmp, filepath.Base(path)); err != nil {
		return err
	}
	return lock.Sync()
}
