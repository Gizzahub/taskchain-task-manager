package taskstore

import (
	"errors"
	"io/fs"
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
	return withBoundOwners(dir, func(r *os.Root, shared *sharedSession) error {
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

func withBoundOwners(dir string, consume boundOperation) (handled bool, err error) {
	r, err := openBoard(dir)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	bound, err := hasRoleReceipt(r)
	if err != nil || !bound {
		return false, err
	}
	return true, withRoleLease(dir, r, consume)
}

func withRoleLease(dir string, r *os.Root, consume boundOperation) (err error) {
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
	release, err := lock(shared.root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	unlock, err := lock(r)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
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
func CheckUnboundWriter(dir string) (err error) {
	r, err := openBoard(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	for _, owner := range []struct {
		name           string
		limit, version int
	}{
		{policyActivationFile, maxModuleActivationBytes, 4}, {idsFile, maxIDsBytes, 5}, {transitionsFile, maxTransitionBytes, 5},
	} {
		version, err := ownerVersion(r, owner.name, owner.limit)
		if err != nil {
			return err
		}
		if version >= owner.version {
			return errors.New("runtime writer unavailable on a role board")
		}
	}
	return nil
}
