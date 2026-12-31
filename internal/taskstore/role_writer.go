package taskstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputvocab"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskruntime"
)

// The proc handle follows this process's executable inode, including after
// replacement of its launch pathname. Never substitute argv[0], a build
// version, a caller-supplied digest or a freshly resolved install path.
func runningRoleArtifact() (string, error) {
	if runtime.GOOS != "linux" {
		return "", errors.New("running role artifact identity unavailable on this platform")
	}
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("invalid running executable")
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", err
	}
	if n != info.Size() {
		return "", errors.New("incomplete executable digest")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type roleWriter struct {
	currentRole
	root     *os.Root
	shared   *sharedSession
	fresh    bool
	receipts []func() error
}

func (w *roleWriter) verifyOwners() error {
	if err := (ClaimRequest{}).checkMode(w.root); err != nil {
		return err
	}
	if err := w.verify(w.root, w.shared); err != nil {
		return err
	}
	for _, verify := range w.receipts {
		if err := verify(); err != nil {
			return err
		}
	}
	return w.checkLease()
}

func (w *roleWriter) require(route string) error {
	for _, entry := range w.role.Support.Routes {
		if entry.Entry == route && entry.Decision == "allow" {
			return nil
		}
	}
	return fmt.Errorf("role writer unavailable: artifact refuses %s", route)
}

// The preflight only selects lock order. The locked read independently
// verifies the entire owner set, route, image and activation generation.
func withWriterLease(cards, owners *os.Root, loc githistory.BoardLocation, route string, use func(*taskruntime.BoardLease) error) error {
	f, err := rolePubCapture(owners)
	if err != nil {
		return err
	}
	v, err := readCompletedRole(cards, f)
	if err != nil {
		return err
	}
	w := roleWriter{currentRole: v}
	if err := w.require(route); err != nil {
		return err
	}
	if !v.profile().Selected() {
		return use(nil)
	}
	digest, err := runningRoleArtifact()
	if err != nil || digest != v.role.Support.ArtifactSHA256 {
		return errors.Join(err, errors.New("role writer unavailable: running artifact digest mismatch"))
	}
	return taskruntime.WithBoardLease(loc, bytesDigest(f.activation), use)
}

func (w *roleWriter) checkLease() error {
	if w.profile().Selected() {
		if w.shared == nil || w.shared.outer == nil {
			return errors.New("role writer unavailable: runtime outer lease required")
		}
		return w.shared.outer.Check(*w.shared.location, bytesDigest(w.files.activation), w.fresh)
	}
	if w.shared != nil && w.shared.outer != nil {
		return errors.New("role selection changed during admission")
	}
	return nil
}

// Only the six Store operations below enter this path. A completed adoption
// already binds source, tree, profile and reviewed evidence to the exact image.
// A fresh policy transaction still requires independent owner acceptance.
func tryRoleWriter[T any](dir, route string, run func(*roleWriter) (T, error)) (result T, handled bool, err error) {
	handled, err = withBoundOwners(dir, route, func(r *os.Root, shared *sharedSession) error {
		view, err := readBoundOwners(r, shared)
		if err != nil {
			return err
		}
		w := &roleWriter{currentRole: view, root: r, shared: shared}
		if err := w.checkLease(); err != nil {
			return err
		}
		if (view.profile().Base == "section-10") != (shared.owners != r) {
			return errors.New("role writer unavailable: profile requires out-of-board engine state")
		}
		if shared.owners != r {
			if err := sameRoleDevice(shared.owners, r); err != nil {
				return err
			}
		}
		switch route {
		case "store.claim", "store.release", "store.create", "store.reserve-ids":
			for _, rec := range view.journal.Records {
				if rec.Kind == "pending" {
					return errors.New("pending transition requires its original request")
				}
			}
		case "store.transition", "store.recover":
		default:
			return errors.New("role writer unavailable")
		}
		if err := w.require(route); err != nil {
			return err
		}
		digest, err := runningRoleArtifact()
		if err != nil {
			return fmt.Errorf("role writer unavailable: %w", err)
		}
		if digest != view.role.Support.ArtifactSHA256 {
			return errors.New("role writer unavailable: running artifact digest mismatch")
		}
		if err := (ClaimRequest{}).checkMode(r); err != nil {
			return err
		}
		result, err = run(w)
		if err != nil {
			return err
		}
		return w.verifyOwners()
	})
	return result, handled, err
}

// Validate the proposed owner set before staging. Recheck the old set at
// publication and advance only the changed file's identity on success.
func (w *roleWriter) publish(name string, raw []byte) error {
	target := w.files
	switch name {
	case idsFile:
		target.ids = raw
	case transitionsFile:
		target.journal = raw
	case claimsFile:
		target.claims = raw
	default:
		return errors.New("unexpected role owner")
	}
	next, err := readCompletedRole(w.root, target)
	if err != nil {
		return err
	}
	if err := w.verifyOwners(); err != nil {
		return err
	}
	initial := name == claimsFile && w.files.claims == nil
	if err := publishOwnerFile(w.shared.owners, name, raw, initial, w.verifyOwners); err != nil {
		return fmt.Errorf("%s publication may have applied; inspect before retry: %w", name, err)
	}
	info, err := w.shared.owners.Lstat(name)
	if err != nil {
		return err
	}
	next.files.identity[name] = info
	if err := next.verify(w.root, w.shared); err != nil {
		return err
	}
	// A durable pending record is now the recovery authority. A subsequent
	// receipt edit cannot turn the original request into fresh admission.
	if name == transitionsFile {
		w.receipts = nil
	}
	w.currentRole = next
	return nil
}

func (w *roleWriter) admission() ([]Entry, claimsLedger, error) {
	if err := w.checkStructure(); err != nil {
		return nil, claimsLedger{}, err
	}
	entries, ledger, err := w.inventory("")
	if err == nil {
		err = w.admitReceipts(entries)
	}
	return entries, ledger, err
}

func (w *roleWriter) checkStructure() error {
	// New work must not compete with a live execution. A recorded
	// recovery or release does not re-enter fresh admission.
	w.fresh = true
	profile := w.profile()
	if err := w.checkLease(); err != nil {
		return err
	}
	for _, zone := range w.policy.KnownDirs() {
		if strings.EqualFold(zone, "manual") {
			return errors.New("role writer unavailable: manual workflow requires receipt enforcement")
		}
	}
	if profile.Base == "section-10" && (w.shared == nil || w.shared.owners == w.root) {
		return errors.New("section-10 requires external state")
	}
	scan, err := boardfiles.ScanRoleRoot(w.root, w.policy, profile)
	if err != nil {
		return err
	}
	if len(scan.Findings) > 0 {
		first := scan.Findings[0]
		return fmt.Errorf("role writer unavailable: %s: %s", first.Path, first.Detail)
	}
	return nil
}

func (w *roleWriter) inventory(skip string) ([]Entry, claimsLedger, error) {
	entries, err := listKnownZones(w.root, skip, w.policy, w.profile())
	if err != nil {
		return nil, claimsLedger{}, err
	}
	return w.capturedLedger(entries)
}

func (w *roleWriter) reservations(entries []Entry, claims claimsLedger, extra []string) (idLedger, error) {
	return observedIDsWithRecords(entries, idLedger{SchemaVersion: 2, Reserved: w.ids.Reserved}, extra, claims, rolePubProjection(w.journal, w.role.History))
}

func (w *roleWriter) saveReservations(ids []string) error {
	if slices.Equal(ids, w.ids.Reserved) {
		return nil
	}
	ledger := w.ids
	ledger.Reserved = ids
	raw, err := json.Marshal(ledger)
	if err != nil {
		return err
	}
	return w.publish(idsFile, raw)
}

func (w *roleWriter) reserveIDs(extra []string, adopt bool) (ReservationResult, error) {
	if adopt {
		return ReservationResult{}, errors.New("role board already has a bound ID ledger")
	}
	entries, claims, err := w.admission()
	if err != nil {
		return ReservationResult{}, err
	}
	ledger, err := w.reservations(entries, claims, extra)
	if err != nil {
		return ReservationResult{}, err
	}
	if err := w.saveReservations(ledger.Reserved); err != nil {
		return ReservationResult{}, err
	}
	return reservationSummary(ledger), nil
}

func (w *roleWriter) create(req CreateRequest, step func(string) error) (entry Entry, err error) {
	if req.Module != "" || req.Category != "" {
		return entry, errors.New("scoped creation unavailable on role board")
	}
	entries, claims, err := w.admission()
	if err != nil {
		return entry, err
	}
	ledger, err := w.reservations(entries, claims, nil)
	if err != nil {
		return entry, err
	}
	entries, err = localScheduling(entries)
	if err != nil {
		return entry, err
	}
	if err := validateGraph(entries); err != nil {
		return entry, err
	}
	prefix, err := createPrefix(req)
	if err != nil {
		return entry, err
	}
	id, err := allocateID(ledger, req.ID, prefix)
	if err != nil {
		return entry, err
	}
	if err := validateDependencies(req.DependsOn, id, entries); err != nil {
		return entry, err
	}
	prepared, err := prepareCreatedCard(id, req)
	if err != nil {
		return entry, err
	}
	if err := w.admitCardReceipt(prepared.Raw, id); err != nil {
		return entry, err
	}
	dest := prepared.Entry.Path
	zone := filepath.Dir(dest)
	if !containsPolicyDir(zone, w.policy) || (isWorkTask(id) && zone != w.policy.InitialZone()) || w.policy.HasFileRole(filepath.ToSlash(dest)) {
		return entry, errors.New("invalid role card destination")
	}
	if err := relocationParents(w.root, dest, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return entry, err
	}
	if _, err := w.root.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		return entry, errors.New("role card destination unavailable")
	}
	if err := w.verifyOwners(); err != nil {
		return entry, err
	}
	name, err := stage(w.shared.owners, prepared.Raw)
	if err != nil {
		return entry, err
	}
	defer func() { err = errors.Join(err, w.shared.owners.Remove(name)) }()
	ledger.Reserved = append(ledger.Reserved, identityKey(id))
	sort.Strings(ledger.Reserved)
	if err := w.saveReservations(ledger.Reserved); err != nil {
		return entry, err
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("ID %s is reserved; inspect card publication before retry: %w", id, err)
		}
	}()
	if step != nil {
		if err := step("after-reservation"); err != nil {
			return entry, err
		}
	}
	if err := w.verifyOwners(); err != nil {
		return entry, err
	}
	if err := ensureTransitionDir(w.root, zone); err != nil {
		return entry, err
	}
	if err := publishCardLink(w.root, w, name, dest); err != nil {
		return entry, err
	}
	if err := syncRelocationDirectory(w.root, zone); err != nil {
		return entry, err
	}
	return prepared.Entry, nil
}

func localScheduling(entries []Entry) ([]Entry, error) {
	return projectSchedulingEntries(entries, func() (bool, error) { return false, nil })
}

func (w *roleWriter) claim(req ClaimRequest, resume, release bool) (ClaimRecord, error) {
	if req.GitLease != "" {
		return ClaimRecord{}, errors.New("remote role claims unavailable")
	}
	entries, ledger, err := w.inventory("")
	if err != nil {
		return ClaimRecord{}, err
	}
	for i, rec := range ledger.Records {
		if rec.Token != req.Token {
			continue
		}
		if rec.ID != req.ID || rec.Owner != req.Owner {
			return ClaimRecord{}, errors.New("claim identity mismatch")
		}
		if release {
			if rec.Status == outputvocab.ClaimReleased {
				return rec, nil
			}
			ledger.Records[i].Status = outputvocab.ClaimReleased
			return w.saveClaim(entries, ledger, i)
		}
		if rec.Status == outputvocab.ClaimHeld {
			return rec, nil
		}
		return ClaimRecord{}, errors.New("claim token already used")
	}
	if release {
		return ClaimRecord{}, errors.New("matching held claim not found")
	}
	if err := w.require("store.release"); err != nil {
		return ClaimRecord{}, err
	}
	for _, rec := range ledger.Records {
		if rec.Status == outputvocab.ClaimHeld && sameIdentity(rec.ID, req.ID) {
			return ClaimRecord{}, errors.New("task is already claimed")
		}
	}
	if err := w.checkStructure(); err != nil {
		return ClaimRecord{}, err
	}
	if err := w.admitReceipts(entries); err != nil {
		return ClaimRecord{}, err
	}
	all := entries
	if !resume {
		entries, err = localScheduling(entries)
		if err != nil {
			return ClaimRecord{}, err
		}
		completion, err := completionForJournal(entries, w.policy, nil, "", "", nil)
		if err != nil {
			return ClaimRecord{}, err
		}
		entries = readyWithCompletion(entries, ledger, w.policy, completion)
	}
	for _, e := range entries {
		if !sameIdentity(e.Card.ID, req.ID) || !isWorkTask(e.Card.ID) {
			continue
		}
		zone := entryZone(e.Path, w.policy)
		if resume && (!(w.policy.Workflow(zone) || w.policy.Parked(zone)) || zone == w.policy.ReadyZone()) {
			continue
		}
		rec := ClaimRecord{ID: req.ID, Owner: req.Owner, Token: req.Token, Status: outputvocab.ClaimHeld}
		ledger.Records = append(ledger.Records, rec)
		if err := ensureReleaseCapacity(ledger); err != nil {
			return ClaimRecord{}, err
		}
		return w.saveClaim(all, ledger, len(ledger.Records)-1)
	}
	return ClaimRecord{}, errors.New("task is not eligible for this claim")
}

func (w *roleWriter) saveClaim(entries []Entry, ledger claimsLedger, index int) (ClaimRecord, error) {
	raw, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return ClaimRecord{}, err
	}
	raw = append(raw, '\n')
	if _, err := decodeClaims(raw, entries); err != nil {
		return ClaimRecord{}, err
	}
	if err := w.publish(claimsFile, raw); err != nil {
		return ClaimRecord{}, err
	}
	return ledger.Records[index], nil
}

// Never project the legacy journal wire back to disk. Preserve the original
// binding on every prior receipt and bind only newly appended records.
func (w *roleWriter) saveJournal(j transitionJournal) error {
	target := w.journal
	target.Records = make([]rolePubRecord, len(j.Records))
	for i, rec := range j.Records {
		binding := w.role.CurrentBindingDigest
		if i < len(w.journal.Records) {
			binding = w.journal.Records[i].Binding
		}
		target.Records[i] = rolePubRecord{transitionRecord: rec, Binding: binding}
	}
	raw, err := json.Marshal(target)
	if err != nil {
		return err
	}
	return w.publish(transitionsFile, raw)
}

func (w *roleWriter) transition(req TransitionRequest, recoverOnly bool, step func(string) error, guard *ReviewGuard) (TransitionResult, error) {
	j := rolePubProjection(w.journal, w.role.History)
	return applyTransition(w.root, j, req, recoverOnly, step, guard, w)
}
