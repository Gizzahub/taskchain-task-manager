package taskstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

// A completed view is derived solely from the pinned files. The adoption
// describes a past cutover, not a fresh expiry, HEAD or claims requirement.
type currentRole struct {
	external bool
	policy   boardpolicy.Policy
	selector rp.Selector
	role     rp.Role
	journal  rolePubJournal
	ids      rolePubIDs
	source   rolePubSource
	files    rolePubFiles
}

func readCompletedRole(r *os.Root, f rolePubFiles) (currentRole, error) {
	var v currentRole
	state, role, err := rolePubReadState(f.activation)
	if err != nil {
		return v, err
	}
	return currentRoleFromState(r, f, state, role)
}

func currentRoleFromState(r *os.Root, f rolePubFiles, state rolePubState, role rp.Role) (currentRole, error) {
	var v currentRole
	if state.Phase != "completed" || !bytes.Equal(state.Canonical, f.policy) {
		return v, errors.New("role source is pending or missing its policy")
	}
	if err := verifyBoardHandle(r, state.Plan.Root); err != nil {
		return v, err
	}
	location, err := githistory.LocateBoard(context.Background(), r.Name())
	if err != nil {
		return v, err
	}
	if location == nil || location.Repository != role.Adoption.Root || location.Board != role.Adoption.Board {
		return v, errors.New("completed role belongs to another Git board")
	}
	journal, ids, err := rolePubReadOwners(state, role, f.journal, f.ids, false)
	if err != nil {
		return v, err
	}
	binding := role.History.Bindings[role.CurrentBindingDigest]
	if binding.SelectionDigest == nil {
		return v, errors.New("current role has no selection")
	}
	v.selector, err = rp.ParseSelector(role.History.Selections[*binding.SelectionDigest])
	if err != nil {
		return v, err
	}
	if !role.Support.Accepts(v.selector) {
		return v, errors.New("unsupported current role selection")
	}
	v.policy, err = boardpolicy.Parse(f.policy)
	if err != nil {
		return v, err
	}
	v.role, v.journal, v.ids = role, journal, ids
	v.files = f
	v.source.tuple, err = role.SourceTuple(state.Authority)
	if err != nil {
		return v, err
	}
	v.source.history, v.source.records, v.source.reserved = role.History, journal.Records, ids.Reserved
	return v, nil
}

// This header selects a decoder only. The complete receipt and current
// owners must validate under the common and board locks before use.
func hasRoleReceipt(r *os.Root) (bool, error) {
	version, err := ownerVersion(r, policyActivationFile, maxModuleActivationBytes)
	return version == 4, err
}

func ownerVersion(r *os.Root, name string, limit int) (int, error) {
	raw, err := boundedSnapshotFile(r, name, limit)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var header struct {
		Version int `json:"schemaVersion"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return 0, err
	}
	return header.Version, nil
}

func verifyLocalReader(r *os.Root, shared *sharedSession) error {
	if shared == nil || shared.root == nil || shared.state != nil {
		return errors.New("current role requires a local Git board and existing owner namespace")
	}
	loc, err := githistory.LocateBoard(context.Background(), r.Name())
	if err != nil {
		return err
	}
	if loc == nil || loc.Repository != shared.location.Repository || loc.Board != shared.location.Board || loc.GitDirectory != shared.location.GitDirectory || loc.CommonDirectory != shared.location.CommonDirectory || loc.NamespaceKey != shared.location.NamespaceKey {
		return errors.New("role owner location changed")
	}
	if err := errors.Join(shared.namespaceLock.check(), shared.ownerLock.check()); err != nil {
		return err
	}
	if err := verifyOwnerRoot(r, shared); err != nil {
		return err
	}
	if err := shared.verifyBoardIdentity(r); err != nil {
		return err
	}
	if _, err := loadSharedState(shared.root); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(errors.New("current role cannot participate in shared state"), err)
	}
	// V1 cannot carry a bundle or storage protocol, even if a second owner
	// file was placed on the board after cutover.
	if err := checkStorageGate(r, transitionJournal{}); err != nil {
		return err
	}
	return checkBundleGate(r, transitionJournal{})
}

func readBoundOwners(r *os.Root, shared *sharedSession) (currentRole, error) {
	if err := verifyLocalReader(r, shared); err != nil {
		return currentRole{}, err
	}
	f, err := rolePubCapture(shared.owners)
	if err != nil {
		return currentRole{}, err
	}
	v, err := readCompletedRole(r, f)
	v.external = shared.owners != r
	if err == nil && v.external && v.profile().Base != "section-10" {
		return currentRole{}, errors.New("external owner requires section-10")
	}
	return v, err
}

func readLockedRole(r *os.Root, shared *sharedSession) (currentRole, error) {
	v, err := readBoundOwners(r, shared)
	if err != nil {
		return currentRole{}, err
	}
	for _, rec := range v.source.records {
		if rec.Kind == "pending" {
			return currentRole{}, errors.New("pending transition requires retry or recovery")
		}
	}
	return v, nil
}

func (v currentRole) verify(r *os.Root, shared *sharedSession) error {
	if err := verifyLocalReader(r, shared); err != nil {
		return err
	}
	after, err := rolePubCapture(shared.owners)
	if err != nil {
		return err
	}
	if !v.files.rolePubOriginal().Equal(after.rolePubOriginal()) {
		return errors.New("role owners changed during read")
	}
	for name, info := range v.files.identity {
		now := after.identity[name]
		if now == nil || !os.SameFile(info, now) || info.Mode() != now.Mode() {
			return errors.New("role owner identity changed during read")
		}
	}
	return nil
}

func (v currentRole) profile() receiptpath.Profile {
	return receiptpath.Profile{Base: v.selector.BaseProfile, Amendment: v.selector.Amendment}
}

// Each projection consumes the captured claims rather than reopening a
// possibly different ledger. Absent and present-but-empty stay distinct.
func (v currentRole) entries(r *os.Root) ([]Entry, claimsLedger, error) {
	profile := v.profile()
	if v.external || profile.Selected() || profile.Base == "section-9" {
		scanRoot := boardfiles.ScanRootWithProfile
		if v.external {
			scanRoot = boardfiles.ScanRoleRoot
		}
		scan, err := scanRoot(r, v.policy, profile)
		if err != nil {
			return nil, claimsLedger{}, err
		}
		if len(scan.Findings) != 0 {
			f := scan.Findings[0]
			return nil, claimsLedger{}, errors.New(f.Path + ": " + f.Detail)
		}
	}
	entries, err := listForProfile(r, "", v.policy, profile)
	if err != nil {
		return nil, claimsLedger{}, err
	}
	return v.capturedLedger(entries)
}

func (v currentRole) capturedLedger(entries []Entry) ([]Entry, claimsLedger, error) {
	var err error
	ledger := claimsLedger{SchemaVersion: 1, Records: []ClaimRecord{}}
	if v.files.claims != nil {
		ledger, err = decodeClaims(v.files.claims, entries)
		if err != nil {
			return nil, claimsLedger{}, err
		}
	}
	return entries, ledger, nil
}
