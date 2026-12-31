package taskruntime

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
)

// BoardLease is scoped to one callback, repository, worktree, board and
// activation image. The caller obtains namespace and board locks inside it.
type BoardLease struct {
	lock       *ownedMutationLock
	location   githistory.BoardLocation
	generation string
	dir        os.FileInfo
}

func WithBoardLease(loc githistory.BoardLocation, generation string, use func(*BoardLease) error) (err error) {
	if runtime.GOOS != "linux" || generation == "" || loc.NamespaceKey == "" || !filepath.IsAbs(loc.CommonDirectory) {
		return errors.New("runtime outer lease unavailable")
	}
	store := newStateStore(loc.CommonDirectory)
	dir, err := boardRuntimeDirectory(loc.CommonDirectory, true)
	if err != nil {
		return err
	}
	lock, err := store.lockOwned()
	if err != nil {
		return err
	}
	l := &BoardLease{lock, loc, generation, dir}
	defer func() { l.lock = nil; err = errors.Join(err, lock.release()) }()
	if err := l.Check(loc, generation, false); err != nil {
		return err
	}
	return use(l)
}

func boardRuntimeDirectory(common string, create bool) (os.FileInfo, error) {
	dir := common
	var info os.FileInfo
	for _, part := range []string{RuntimeStateDir, "task-runtime", "v1"} {
		dir = filepath.Join(dir, part)
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				return nil, err
			}
		}
		var err error
		info, err = os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil, errors.Join(err, errors.New("unsafe runtime ledger directory"))
		}
	}
	return info, nil
}

// Check reuses the held lease. Fresh writes require a drained runtime, while
// release and durable recovery retain their original identity requirements.
func (l *BoardLease) Check(loc githistory.BoardLocation, generation string, fresh bool) error {
	if l == nil || l.lock == nil || l.location != loc || generation != l.generation {
		return errAuthorityLeaseExpired
	}
	dir, err := boardRuntimeDirectory(loc.CommonDirectory, false)
	if err != nil || !os.SameFile(l.dir, dir) {
		return errAuthorityLeaseExpired
	}
	if err := l.lock.validate(); err != nil {
		return err
	}
	if !fresh {
		return nil
	}
	s := l.lock.store
	for _, path := range []string{s.executionsPath(), s.receiptsPath()} {
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() {
			return errors.Join(err, errors.New("unsafe runtime ledger"))
		}
	}
	runs, err := s.load()
	if err != nil {
		return err
	}
	receipts, err := s.latestReceipts()
	if err != nil {
		return err
	}
	for _, r := range receipts {
		if r.Task == "" || !TerminalStatus(r.Status) {
			return errors.New("unresolved runtime receipt")
		}
	}
	for _, run := range runs {
		receipt, ok := receipts[run.Task]
		if !ok || !validTerminalReceipt(run, receipt) {
			return errors.New("active runtime execution")
		}
	}
	return l.lock.validate()
}
