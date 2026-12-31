package taskstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

// The external authority must independently verify the operator's acceptance,
// running artifact and quiescence under the lease. It supplies the trusted clock.
// No public command or ordinary Store writer installs this authority yet.
type rolePubAdmission func(adoption, artifact string) (time.Time, error)

type rolePubFiles struct {
	activation, journal, ids, policy, claims []byte
	identity                                 map[string]fs.FileInfo
}

func rolePubCapture(r *os.Root) (rolePubFiles, error) {
	f := rolePubFiles{identity: make(map[string]fs.FileInfo)}
	for _, item := range []struct {
		name  string
		limit int
		dest  *[]byte
	}{
		{policyActivationFile, maxModuleActivationBytes, &f.activation}, {transitionsFile, maxTransitionBytes, &f.journal},
		{idsFile, maxIDsBytes, &f.ids}, {policyFile, 64 << 10, &f.policy}, {claimsFile, maxClaimsBytes, &f.claims},
	} {
		info, err := r.Lstat(item.name)
		if item.name == claimsFile && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return f, err
		}
		if !info.Mode().IsRegular() || info.Size() > int64(item.limit) {
			return f, fmt.Errorf("invalid publication owner %s", item.name)
		}
		raw, err := boundedSnapshotFile(r, item.name, item.limit)
		if err != nil {
			return f, err
		}
		after, err := r.Lstat(item.name)
		if err != nil || !os.SameFile(info, after) {
			return f, fmt.Errorf("publication owner changed while reading %s", item.name)
		}
		f.identity[item.name] = info
		*item.dest = raw
	}
	return f, nil
}

func (f rolePubFiles) rolePubOriginal() rp.Original {
	o := rp.Original{Journal: bytesDigest(f.journal), IDs: bytesDigest(f.ids), Policy: bytesDigest(f.policy), Activation: bytesDigest(f.activation)}
	if f.claims != nil {
		h := bytesDigest(f.claims)
		o.Claims = rp.Claims{Exists: true, SHA256: &h}
	}
	return o
}

func rolePubSnapshot(r *os.Root, s rolePubState, role rp.Role) (string, error) {
	j, ids, err := rolePubReadOwners(s, role, s.Plan.JournalTarget, s.Plan.IDTarget, true)
	if err != nil {
		return "", err
	}
	policy, err := boardpolicy.Parse(s.Canonical)
	if err != nil {
		return "", err
	}
	if err := admitBoardFiles(r, policy); err != nil {
		return "", err
	}
	return policySnapshotWithLedger(r, policy, rolePubProjection(j, role.History), nil, nil, &idLedger{SchemaVersion: 2, Reserved: ids.Reserved})
}

func rolePubAdmit(r *os.Root, session *sharedSession, s rolePubState, role rp.Role, admit rolePubAdmission) error {
	if admit == nil {
		return errors.New("publication requires independent support acceptance")
	}
	route := "policy.revise"
	if role.Adoption.Source.Kind == rp.SourceLegacy {
		route = "policy.upgrade"
	}
	allowed := false
	for _, entry := range role.Support.Routes {
		if entry.Entry == route && entry.Decision == "allow" {
			allowed = true
		}
	}
	if !allowed {
		return errors.New("artifact refuses publication route")
	}
	if err := rolePubVerifyInputs(r, session, s, role); err != nil {
		return err
	}
	now, err := admit(role.AdoptionDigest, role.Support.ArtifactSHA256)
	if err != nil {
		return err
	}
	if err := role.Adoption.CheckWindow(now); err != nil {
		return err
	}
	// A board lock coordinates writers, but does not freeze Git or manual edits.
	// Revalidate the acknowledged inputs after the external decision.
	return rolePubVerifyInputs(r, session, s, role)
}

func rolePubVerifyInputs(r *os.Root, session *sharedSession, s rolePubState, role rp.Role) error {
	snap, err := rolePubSnapshot(r, s, role)
	if err != nil {
		return err
	}
	if snap != s.Plan.Snapshot {
		return errors.New("publication snapshot changed")
	}
	inventory, err := githistory.InspectWorktrees(context.Background(), session.location.Repository, session.location.Board)
	if err != nil {
		return err
	}
	for _, wt := range inventory.Worktrees {
		if wt.Path == role.Adoption.Root && wt.HEAD == s.Plan.Head && !wt.Bare && !wt.Locked && !wt.Prunable {
			return nil
		}
	}
	return errors.New("publication requires the acknowledged Git worktree and HEAD")
}

// Supply either fresh transport or only the saved adoption digest. Recovery
// dispatch precedes any legacy journal/IDs reader, including in mixed states.
func rolePubApply(dir string, transport []byte, resume string, admit rolePubAdmission, step func(string) error) (authority string, err error) {
	fresh := resume == ""
	if fresh != (len(transport) > 0) || (!fresh && !sharedHex64.MatchString(resume)) {
		return "", errors.New("expected one role publication or exact recovery ID")
	}
	session, release, err := acquireSharedForPolicy(dir)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	if session == nil || session.state != nil {
		return "", errors.New("role publication requires a local Git board")
	}
	r, err := openBoard(dir)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	unlock, err := lock(r)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err := session.verifyBoardIdentity(r); err != nil {
		return "", err
	}
	f, err := rolePubCapture(r)
	if err != nil {
		return "", err
	}
	raw := f.activation
	if fresh {
		prepared, err := rolePubPrepare(r, f, transport)
		if err != nil {
			return "", err
		}
		raw, err = json.Marshal(prepared)
		if err != nil {
			return "", err
		}
	}
	s, role, err := rolePubReadState(raw)
	if err != nil {
		return "", err
	}
	if role.Adoption.Root != session.location.Repository || role.Adoption.Board != session.location.Board {
		return "", errors.New("role publication belongs to another board")
	}
	if !fresh && resume != role.AdoptionDigest {
		return "", errors.New("different role publication request")
	}
	if s.Phase == "completed" {
		if !bytes.Equal(f.policy, s.Canonical) {
			return "", errors.New("completed policy changed")
		}
		if _, _, err := rolePubReadOwners(s, role, f.journal, f.ids, false); err != nil {
			return "", err
		}
		return s.Authority, nil
	}
	// Prepare every receipt before the first durable write. A longer phase
	// spelling must not strand a pending record at the size limit.
	receipts := map[string][]byte{}
	for _, phase := range []string{"pending", "ids-published", "completed"} {
		image := s
		image.Phase = phase
		b, err := json.Marshal(image)
		if err != nil {
			return "", err
		}
		if len(b) > maxModuleActivationBytes {
			return "", errors.New("publication receipt exceeds 4 MiB")
		}
		receipts[phase] = b
	}
	p := s.Plan
	if fresh {
		if err := bundleStep(step, "before-pending"); err != nil {
			return "", err
		}
		if err := rolePubAdmit(r, session, s, role, admit); err != nil {
			return "", err
		}
	} else {
		current := f.rolePubOriginal()
		current.Activation = p.OriginalActivation
		for _, item := range []struct {
			got      *[]byte
			target   []byte
			digest   *string
			original string
		}{
			{&f.ids, p.IDTarget, &current.IDs, p.OriginalIDs}, {&f.journal, p.JournalTarget, &current.Journal, p.OriginalJournal}, {&f.policy, s.Canonical, &current.Policy, p.OriginalPolicy},
		} {
			if bytes.Equal(*item.got, item.target) {
				*item.digest = item.original
			}
		}
		if !current.Equal(role.Adoption.Original) {
			return "", errors.New("pending publication conflict: preserve owners and claims")
		}
		if s.Phase == "ids-published" && !bytes.Equal(f.ids, p.IDTarget) {
			return "", errors.New("published ID ledger changed")
		}
	}
	for _, op := range []struct {
		name   string
		dest   *[]byte
		target []byte
		phase  string
		skip   bool
	}{
		{policyActivationFile, &f.activation, receipts["pending"], "pending", !fresh},
		{idsFile, &f.ids, p.IDTarget, "ids", false},
		{policyActivationFile, &f.activation, receipts["ids-published"], "ids-published", s.Phase == "ids-published"},
		{transitionsFile, &f.journal, p.JournalTarget, "journal", false},
		{policyFile, &f.policy, s.Canonical, "policy", false},
		{policyActivationFile, &f.activation, receipts["completed"], "completed", false},
	} {
		if op.skip {
			continue
		}
		if err := session.verifyBoardIdentity(r); err != nil {
			return "", err
		}
		observed, err := rolePubCapture(r)
		if err != nil {
			return "", err
		}
		if !observed.rolePubOriginal().Equal(f.rolePubOriginal()) {
			return "", errors.New("owner changed during publication")
		}
		for name, info := range f.identity {
			current := observed.identity[name]
			if current == nil || !os.SameFile(info, current) || info.Mode() != current.Mode() {
				return "", fmt.Errorf("publication owner identity changed: %s", name)
			}
		}
		f.identity = observed.identity
		if !bytes.Equal(*op.dest, op.target) {
			if err := publishPolicyActivationFile(r, op.name, op.target, false); err != nil {
				return "", fmt.Errorf("role publication %s: %w", op.phase, err)
			}
			*op.dest = op.target
			after, err := r.Lstat(op.name)
			if err != nil {
				return "", err
			}
			f.identity[op.name] = after
		}
		if err := bundleStep(step, "after-"+op.phase); err != nil {
			return "", err
		}
	}
	return s.Authority, nil
}
