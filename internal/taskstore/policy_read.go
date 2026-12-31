package taskstore

import (
	"errors"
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
		return consume(view.policy, receiptpath.Profile{Base: view.selector.BaseProfile, Amendment: view.selector.Amendment})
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

func withRoleLease(dir string, r *os.Root, consume func(*os.Root, currentRole) error) (err error) {
	// A reader cannot bootstrap the common namespace. Only transient locks
	// in the two already present owner directories may be acquired.
	shared, closeShared, err := openSharedReadOnly(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeShared()) }()
	if shared == nil || shared.root == nil || shared.state != nil {
		return errors.New("role read needs an existing local Git namespace")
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
	view, err := readLockedRole(r, shared)
	if err != nil {
		return err
	}
	if err := consume(r, view); err != nil {
		return err
	}
	return view.verify(r, shared)
}

type boardProjection struct {
	entries    []Entry
	ledger     claimsLedger
	policy     boardpolicy.Policy
	completion completionIndex
}

// Only read projections dispatch to the completed role reader. All mutation
// sessions still require the original journal and ID validators.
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
