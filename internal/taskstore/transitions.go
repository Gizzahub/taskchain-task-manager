package taskstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputvocab"
)

const (
	transitionsFile    = ".task-manager-transitions.json"
	maxCardBytes       = 1 << 20
	maxTransitionBytes = 8 << 20
)

type TransitionRequest struct{ ID, Owner, Token, RequestID, From, To string }

// ReviewGuard binds a review request to board-relative slash paths, the raw
// source bytes and the active policy. Both digests use lowercase hexadecimal.
type ReviewGuard struct {
	Source, Target             string
	SourceSHA256, PolicyDigest string
}

type TransitionResult struct {
	RequestID string                   `json:"requestId"`
	ID        string                   `json:"id"`
	From      string                   `json:"from"`
	To        string                   `json:"to"`
	Path      string                   `json:"path"`
	Status    outputvocab.ResultStatus `json:"status"`
	Warnings  []BoardWarning           `json:"warnings,omitempty"`
}

type transitionRecord struct {
	PolicyDigest string `json:"policyDigest,omitempty"`
	Kind         string `json:"kind"`
	RequestID    string `json:"requestId"`
	ID           string `json:"id"`
	Owner        string `json:"owner"`
	Token        string `json:"token"`
	From         string `json:"from"`
	To           string `json:"to"`
	Source       string `json:"source"`
	Target       string `json:"target"`
	Mode         uint32 `json:"mode"`
	Original     []byte `json:"original,omitempty"`
	Patched      []byte `json:"patched,omitempty"`
	Status       string `json:"status"`
}
type transitionJournal struct {
	SchemaVersion   int                     `json:"schemaVersion"`
	Records         []transitionRecord      `json:"records"`
	PolicyDigest    string                  `json:"policyDigest,omitempty"`
	BundleProtocol  int                     `json:"bundleProtocol,omitempty"`
	StorageProtocol int                     `json:"storageProtocol,omitempty"`
	PolicyAuthority *policyAuthorityBinding `json:"policyAuthority,omitempty"`
	PolicyHistory   map[string][]byte       `json:"policyHistory,omitempty"`
}

type policyAuthorityBinding struct {
	AuthorityID string `json:"authorityId"`
	Scope       string `json:"scope"`
	Namespace   string `json:"namespace"`
}

func Transition(dir string, req TransitionRequest) (TransitionResult, error) {
	return transitionWithStep(dir, req, nil)
}

// TransitionToReview starts a fresh doing-to-review transition only if the
// guarded snapshot still matches under the board lock. Use Recover for a
// recorded request, including one interrupted after journal publication.
func TransitionToReview(dir string, req TransitionRequest, guard ReviewGuard) (TransitionResult, error) {
	if req.From != "doing" || req.To != "review" {
		return TransitionResult{}, errors.New("guarded transition requires doing to review")
	}
	return executeTransitionWithGuard(dir, req, false, nil, &guard)
}

// transitionWithStep is package-private so crash-boundary tests can inject a
// deterministic interruption without a process-global hook.
func transitionWithStep(dir string, req TransitionRequest, step func(string) error) (TransitionResult, error) {
	return executeTransition(dir, req, false, step)
}

func Recover(dir string, req TransitionRequest) (TransitionResult, error) {
	return executeTransition(dir, req, true, nil)
}

func executeTransition(dir string, req TransitionRequest, recoverOnly bool, step func(string) error) (TransitionResult, error) {
	return executeTransitionWithGuard(dir, req, recoverOnly, step, nil)
}

func executeTransitionWithGuard(dir string, req TransitionRequest, recoverOnly bool, step func(string) error, guard *ReviewGuard) (result TransitionResult, err error) {
	if err := validateTransitionIdentity(req); err != nil {
		return result, err
	}
	route := "store.transition"
	if recoverOnly {
		route = "store.recover"
	}
	if result, handled, err := tryRoleWriter(dir, route, func(w *roleWriter) (TransitionResult, error) { return w.transition(req, recoverOnly, step, guard) }); handled || err != nil {
		return result, err
	}
	session, err := openBoardSession(dir)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, session.close()) }()
	r := session.root
	j, err := loadTransitions(r)
	if err != nil {
		return result, err
	}
	return applyTransition(r, j, req, recoverOnly, step, guard, nil)
}

func applyTransition(r *os.Root, j transitionJournal, req TransitionRequest, recoverOnly bool, step func(string) error, guard *ReviewGuard, w *roleWriter) (result TransitionResult, err error) {
	for _, rec := range j.Records {
		if rec.Kind == "pending" && rec.RequestID != req.RequestID {
			return result, errors.New("pending transition requires its original request")
		}
	}
	for _, rec := range j.Records {
		if rec.RequestID != req.RequestID {
			continue
		}
		if guard != nil {
			return result, errors.New("transition request ID already recorded; use Recover with the original request")
		}
		if !sameTransition(rec, req) {
			return result, errors.New("request ID already used by different transition")
		}
		if rec.Kind == "completed" {
			return transitionResult(rec), nil
		}
		return finishRecordedTransition(r, j, rec, req, step, w)
	}
	if recoverOnly {
		return result, errors.New("matching transition not found; recover never starts a new operation")
	}
	if w != nil {
		if err := w.require("store.recover"); err != nil {
			return result, err
		}
	}
	policy, err := transitionWritePolicy(r, j, w)
	if err != nil {
		return result, err
	}
	if err := validateTransitionForPolicy(req, policy); err != nil {
		return result, err
	}
	var entries []Entry
	if w == nil {
		if err := admitBoardFiles(r, policy); err != nil {
			return result, err
		}
		entries, err = listLocked(r)
	} else {
		entries, _, err = w.admission()
	}
	if err != nil {
		return result, err
	}
	rec, err := prepareBoardTransition(r, entries, req, policy, j.PolicyDigest, guard, w)
	if err != nil {
		return result, err
	}
	j.Records = append(j.Records, rec)
	if w != nil {
		if err := w.saveJournal(j); err != nil {
			return result, err
		}
		return finishRecordedTransition(r, j, rec, req, step, w)
	}
	if err := validateTransitionCapacity(j); err != nil {
		return result, err
	}
	if err := publishTransitionJournal(r, j); err != nil {
		return result, err
	}
	return finishRecordedTransition(r, j, rec, req, step, w)
}

func ClaimResume(dir string, req ClaimRequest) (record ClaimRecord, err error) {
	if err := validateClaimRequest(req); err != nil {
		return ClaimRecord{}, err
	}
	if result, handled, err := tryRoleWriter(dir, "store.claim", func(w *roleWriter) (ClaimRecord, error) { return w.claim(req, true, false) }); handled || err != nil {
		return result, err
	}
	session, err := openBoardSession(dir)
	if err != nil {
		return ClaimRecord{}, err
	}
	defer func() { err = errors.Join(err, session.close()) }()
	r := session.root
	if err := req.checkMode(r); err != nil {
		return ClaimRecord{}, err
	}
	if err := rejectPendingTransitions(r); err != nil {
		return ClaimRecord{}, err
	}
	entries, err := listLocked(r)
	if err != nil {
		return ClaimRecord{}, err
	}
	j, err := loadClaims(r, entries)
	if err != nil {
		return ClaimRecord{}, err
	}
	for _, rec := range j.Records {
		if rec.Token == req.Token {
			if rec.ID == req.ID && rec.Owner == req.Owner && rec.Status == outputvocab.ClaimHeld {
				return req.verifyHeld(r, rec)
			}
			return ClaimRecord{}, errors.New("claim token already used")
		}
	}
	for _, rec := range j.Records {
		if rec.Status == outputvocab.ClaimHeld && sameIdentity(rec.ID, req.ID) {
			return ClaimRecord{}, fmt.Errorf("task %s is already claimed", req.ID)
		}
	}
	var found Entry
	policy, err := policyForBoard(r)
	if err != nil {
		return ClaimRecord{}, err
	}
	for _, entry := range entries {
		zone := entryZone(entry.Path, policy)
		if sameIdentity(entry.Card.ID, req.ID) && isWorkTask(entry.Card.ID) && (policy.Workflow(zone) || policy.Parked(zone)) && zone != policy.ReadyZone() {
			found = entry
			break
		}
	}
	if found.Card.ID == "" {
		return ClaimRecord{}, fmt.Errorf("task %s is not resumable", req.ID)
	}
	if err := admitBoardFiles(r, policy); err != nil {
		return ClaimRecord{}, err
	}
	return req.reserve(r, j)
}

func validateTransitionRequest(req TransitionRequest) error {
	return validateTransitionForPolicy(req, currentPolicy())
}

func validateTransitionIdentity(req TransitionRequest) error {
	if !validClaimID(req.ID) || !validClaimOwner(req.Owner) || !claimToken.MatchString(req.Token) || !claimToken.MatchString(req.RequestID) {
		return errors.New("invalid transition identity")
	}
	return nil
}

func validateTransitionForPolicy(req TransitionRequest, policy boardpolicy.Policy) error {
	if err := validateTransitionIdentity(req); err != nil {
		return err
	}
	if !(policy.Workflow(req.From) || policy.Parked(req.From)) || !policy.Workflow(req.To) || req.From == req.To || !policy.Allows(req.From, req.To) {
		return errors.New("unsupported transition")
	}
	return nil
}
func sameTransition(rec transitionRecord, req TransitionRequest) bool {
	return rec.ID == req.ID && rec.Owner == req.Owner && rec.Token == req.Token && rec.From == req.From && rec.To == req.To
}
func transitionResult(rec transitionRecord) TransitionResult {
	return TransitionResult{RequestID: rec.RequestID, ID: rec.ID, From: rec.From, To: rec.To, Path: rec.Target, Status: outputvocab.Completed}
}

func prepareTransition(r *os.Root, entries []Entry, req TransitionRequest, policy boardpolicy.Policy, digest string, guard *ReviewGuard) (transitionRecord, error) {
	return prepareBoardTransition(r, entries, req, policy, digest, guard, nil)
}

func prepareBoardTransition(r *os.Root, entries []Entry, req TransitionRequest, policy boardpolicy.Policy, digest string, guard *ReviewGuard, w *roleWriter) (transitionRecord, error) {
	var err error
	if w == nil {
		entries, err = schedulingEntries(r, entries)
	} else {
		entries, err = localScheduling(entries)
	}
	if err != nil {
		return transitionRecord{}, err
	}
	var entry Entry
	for _, e := range entries {
		if sameIdentity(e.Card.ID, req.ID) && isWorkTask(e.Card.ID) {
			entry = e
			break
		}
	}
	if entry.Card.ID == "" || entryZone(entry.Path, policy) != req.From {
		return transitionRecord{}, errors.New("source card does not match transition")
	}
	var completion completionIndex
	if w == nil {
		completion, err = completionForBoard(r, entries, policy)
	} else {
		completion, err = completionForJournal(entries, policy, nil, "", "", nil)
	}
	if err != nil {
		return transitionRecord{}, err
	}
	for _, e := range entries {
		if sameIdentity(e.Card.ID, req.ID) && e.Path != entry.Path {
			return transitionRecord{}, errors.New("duplicate task ID")
		}
	}
	if req.To == "doing" || req.To == policy.DoneZone() {
		for _, dep := range entry.Card.DependsOn {
			if !completion.done(dep) {
				return transitionRecord{}, errors.New("dependency is not done")
			}
		}
	}
	var held *ClaimRecord
	var claims claimsLedger
	if w == nil {
		claims, err = loadClaims(r, entries)
	} else {
		_, claims, err = w.capturedLedger(entries)
	}
	if err != nil {
		return transitionRecord{}, err
	}
	for i := range claims.Records {
		if sameIdentity(claims.Records[i].ID, req.ID) && claims.Records[i].Status == outputvocab.ClaimHeld {
			held = &claims.Records[i]
		}
	}
	if held == nil || held.Owner != req.Owner || held.Token != req.Token {
		return transitionRecord{}, errors.New("matching held claim not found")
	}
	info, err := r.Lstat(entry.Path)
	if err != nil {
		return transitionRecord{}, err
	}
	if !info.Mode().IsRegular() {
		return transitionRecord{}, errors.New("source card is not regular")
	}
	raw, err := readTransitionCard(r, entry.Path)
	if err != nil {
		return transitionRecord{}, err
	}
	if len(raw) > maxCardBytes {
		return transitionRecord{}, errors.New("card exceeds 1 MiB")
	}
	doc, err := card.Parse(raw)
	if err != nil {
		return transitionRecord{}, err
	}
	status, ok := policy.Status(req.To)
	if !ok {
		return transitionRecord{}, errors.New("transition destination has no status")
	}
	patched, _, err := doc.SetStatusCell(status)
	if err != nil {
		return transitionRecord{}, err
	}
	target, err := transitionTargetPath(entry.Path, req.From, req.To, policy)
	if err != nil {
		return transitionRecord{}, err
	}
	if _, err := r.Lstat(target); err == nil {
		return transitionRecord{}, errors.New("transition target already exists")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return transitionRecord{}, err
	}
	rec := transitionRecord{Kind: "pending", RequestID: req.RequestID, ID: req.ID, Owner: req.Owner, Token: req.Token, From: req.From, To: req.To, Source: entry.Path, Target: target, Mode: uint32(info.Mode().Perm()), Original: raw, Patched: patched, Status: "pending"}
	rec.PolicyDigest = digest
	if err := validateTransitionRecordWithPolicy(rec, policy); err != nil {
		return transitionRecord{}, err
	}
	if guard != nil {
		if err := guard.check(rec, doc.View().ID, policy); err != nil {
			return transitionRecord{}, err
		}
	}
	return rec, nil
}

func (guard ReviewGuard) check(rec transitionRecord, cardID string, policy boardpolicy.Policy) error {
	if cardID != rec.ID || guard.Source != rec.Source || guard.Target != rec.Target {
		return errors.New("review guard does not match card ID or transition paths")
	}
	if guard.SourceSHA256 != bytesDigest(rec.Original) {
		return errors.New("review guard does not match source bytes")
	}
	// Legacy journals omit the digest even though the default policy applies.
	digest, err := policy.Digest()
	if err != nil {
		return err
	}
	if guard.PolicyDigest != digest {
		return errors.New("review guard does not match active policy")
	}
	return nil
}
