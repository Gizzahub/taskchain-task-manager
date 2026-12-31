package taskstore

import (
	"context"
	"errors"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardstate"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskruntime"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
)

// ReadActivePolicy returns the policy bound to the board's active journal and
// activation authority. It is read-only: unlike writer sessions it creates no
// lock or shared namespace state, and it refuses an observation while a writer
// lock is present. Callers must not parse the tracked policy file themselves.
func ReadActivePolicy(dir string) (policy boardpolicy.Policy, err error) {
	r, err := openBoard(dir)
	if err != nil {
		return boardpolicy.Policy{}, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()

	shared, release, err := openSharedReadOnly(dir)
	if err != nil {
		return boardpolicy.Policy{}, err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err := rejectReadOnlyLock(r, "task board"); err != nil {
		return boardpolicy.Policy{}, err
	}
	if bound, err := hasRoleReceipt(r); err != nil {
		return boardpolicy.Policy{}, err
	} else if bound {
		return boardpolicy.Policy{}, errors.New("role policy unavailable without a current-worktree owner lease")
	}
	if err := shared.verifyBoard(r); err != nil {
		return boardpolicy.Policy{}, err
	}
	return policyForBoard(r)
}

// WithCurrentPolicy is for current-worktree observations only. A bound role
// policy must be consumed before the owner locks are released. Neither the
// policy nor any result may be used if this function returns an error.
// Do not use it to authorize writes, probes or historical snapshots.
func WithCurrentPolicy(dir string, consume func(boardpolicy.Policy, receiptpath.Profile) error) (err error) {
	handled, err := withCurrentRole(dir, func(_ *os.Root, view currentRole) error {
		return consume(view.policy, view.profile())
	})
	if handled || err != nil {
		return err
	}
	policy, err := ReadActivePolicy(dir)
	if err != nil {
		return err
	}
	return consume(policy, receiptpath.Profile{})
}

// A header is only a dispatch hint. Both the legacy and role branches must
// independently verify authority. Never fall back after a role read fails.
func withCurrentRole(dir string, consume func(*os.Root, currentRole) error) (handled bool, err error) {
	return withBoundOwners(dir, "", func(r *os.Root, shared *sharedSession) error {
		view, err := readLockedRole(r, shared)
		if err != nil {
			return err
		}
		if err := consume(r, view); err != nil {
			return err
		}
		return view.verify(r, shared)
	})
}

type boundOperation func(*os.Root, *sharedSession) error

func withBoundOwners(dir, route string, consume boundOperation) (handled bool, err error) {
	r, err := openBoard(dir)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	loc, err := githistory.LocateBoard(context.Background(), dir)
	if err != nil {
		return false, err
	}
	external, err := boardstate.External(loc)
	if err != nil {
		return true, err
	}
	owners := r
	if external != nil {
		defer func() { err = errors.Join(err, external.Close()) }()
		owners = external
	} else if bound, err := hasRoleReceipt(r); err != nil || !bound {
		return false, err
	}
	if loc == nil {
		return true, errors.New("role operation requires Git")
	}
	locked := func(outer *taskruntime.BoardLease) error {
		return withRoleLease(dir, r, owners, outer, consume)
	}
	if route != "" {
		return true, withWriterLease(r, owners, *loc, route, locked)
	}
	return true, locked(nil)
}

func withRoleLease(dir string, r, owners *os.Root, outer *taskruntime.BoardLease, consume boundOperation) (err error) {
	// A reader cannot bootstrap the common namespace. Only transient locks
	// in the two already present owner directories may be acquired.
	shared, closeShared, err := openSharedReadOnly(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeShared()) }()
	if shared == nil || shared.root == nil || shared.state != nil {
		return errors.New("role operation needs an existing local Git namespace")
	}
	shared.namespaceLock, err = lockRoleRoot(shared.root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, shared.namespaceLock.close()) }()
	shared.owners, shared.outer = owners, outer
	if err := verifyOwnerRoot(r, shared); err != nil {
		return err
	}
	shared.ownerLock, err = lockRoleRoot(owners)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, shared.ownerLock.close()) }()
	return consume(r, shared)
}

type boardProjection struct {
	entries    []Entry
	ledger     claimsLedger
	policy     boardpolicy.Policy
	completion completionIndex
}

// Read projections cannot grant write access or bypass pending recovery.
func readBoardProjection(dir string, schedule bool) (v boardProjection, err error) {
	handled, err := withCurrentRole(dir, func(r *os.Root, role currentRole) error {
		var err error
		v.policy = role.policy
		v.entries, v.ledger, err = role.entries(r)
		if err != nil {
			return err
		}
		if schedule {
			// readLockedRole has already rejected every storage/archival marker.
			v.entries, err = projectSchedulingEntries(v.entries, func() (bool, error) { return false, nil })
			if err != nil {
				return err
			}
			v.completion, err = completionForJournal(v.entries, v.policy, nil, "", "", nil)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if handled || err != nil {
		return v, err
	}
	session, err := openBoardSession(dir)
	if err != nil {
		return v, err
	}
	defer func() { err = errors.Join(err, session.close()) }()
	r := session.root
	if err := rejectPendingTransitions(r); err != nil {
		return v, err
	}
	v.entries, err = listLocked(r)
	if err != nil {
		return v, err
	}
	v.ledger, err = loadClaims(r, v.entries)
	if err != nil || !schedule {
		return v, err
	}
	v.policy, err = policyForBoard(r)
	if err != nil {
		return v, err
	}
	v.entries, err = schedulingEntries(r, v.entries)
	if err != nil {
		return v, err
	}
	v.completion, err = completionForBoard(r, v.entries, v.policy)
	return v, err
}

// CheckUnboundWriter is a negative gate for runtime operations that cannot
// consume a completed role. It grants no Store authority. Missing legacy
// boards have no owner. A partial role publication must still refuse.
func CheckUnboundWriter(dir string) error { return boardstate.CheckUnboundWriter(dir) }
