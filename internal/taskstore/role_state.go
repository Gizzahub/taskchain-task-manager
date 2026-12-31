package taskstore

import (
	"errors"
	"io/fs"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardstate"
)

// The two roots coincide on the original layout. The external layout keeps
// both the transient writer lock and persistent owners out of the card tree.
func verifyOwnerRoot(cards *os.Root, s *sharedSession) (err error) {
	ext, err := boardstate.External(s.location)
	if err != nil {
		return err
	}
	if ext == nil {
		if s.owners != cards {
			return errors.New("external owner disappeared")
		}
		return nil
	}
	defer func() { err = errors.Join(err, ext.Close()) }()
	if s.owners == cards {
		return errors.New("external role owner appeared")
	}
	expected, err := s.owners.Stat(".")
	if err != nil {
		return err
	}
	got, err := ext.Stat(".")
	if err != nil || !os.SameFile(expected, got) {
		return errors.New("external owner changed")
	}
	// No old owner, staged mutation or old lock may compete with this state.
	entries, err := fs.ReadDir(cards.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if boardstate.Classify(entry.Name()) != boardstate.Unknown {
			return errors.New("mixed in-board and external engine state")
		}
	}
	if err := checkStorageGate(ext, transitionJournal{}); err != nil {
		return err
	}
	if err := checkBundleGate(ext, transitionJournal{}); err != nil {
		return err
	}
	return (ClaimRequest{}).checkMode(ext)
}

type roleLock struct {
	root    *os.Root
	held    *os.File
	release func() error
}

func lockRoleRoot(r *os.Root) (*roleLock, error) {
	release, err := lock(r)
	if err != nil {
		return nil, err
	}
	held, err := r.Open(".task-manager.lock")
	if err != nil {
		return nil, errors.Join(err, errors.New("role lock identity unavailable"))
	}
	l := &roleLock{r, held, release}
	if err := l.check(); err != nil {
		return nil, errors.Join(err, held.Close())
	}
	return l, nil
}

func (l *roleLock) check() error {
	if l == nil {
		return errors.New("missing role lock")
	}
	acquired, err := l.held.Stat()
	if err != nil || !acquired.IsDir() {
		return errors.New("role lock identity unavailable")
	}
	current, err := l.root.Lstat(".task-manager.lock")
	if err != nil || !os.SameFile(current, acquired) {
		return errors.New("role lock replaced")
	}
	return nil
}

func (l *roleLock) close() error {
	if err := l.check(); err != nil {
		return errors.Join(err, l.held.Close())
	}
	return errors.Join(l.release(), l.held.Close())
}

func cardStageRoot(cards *os.Root, w *roleWriter) *os.Root {
	if w != nil {
		return w.shared.owners
	}
	return cards
}

func publishCardLink(cards *os.Root, w *roleWriter, name, target string) error {
	if w != nil {
		if err := w.verifyOwners(); err != nil {
			return err
		}
		if w.shared.owners != cards {
			return linkExternalCard(w.shared.owners, cards, name, target)
		}
	}
	return cards.Link(name, target)
}
