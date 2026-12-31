package taskstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

// These envelopes are separate from the legacy activation and journal types.
// In particular, local IDs now have a durable target and records keep their
// original binding across later changes of selection.
type rolePubPlan struct {
	Root               string         `json:"root"`
	Head               string         `json:"head"`
	Snapshot           string         `json:"snapshot"`
	OriginalJournal    string         `json:"originalJournal"`
	TargetJournal      string         `json:"targetJournal"`
	OriginalPolicy     string         `json:"originalPolicy"`
	OriginalActivation string         `json:"originalActivation"`
	OriginalIDs        string         `json:"originalIds"`
	TargetIDs          string         `json:"targetIds"`
	IDTarget           []byte         `json:"idTarget"`
	JournalTarget      []byte         `json:"journalTarget"`
	OriginalClaims     map[string]any `json:"originalClaims"`
}

type rolePubState struct {
	Version   int             `json:"schemaVersion"`
	Phase     string          `json:"phase"`
	Authority string          `json:"authorityId"`
	Scope     string          `json:"scope"`
	Namespace string          `json:"namespace"`
	Canonical []byte          `json:"canonical"`
	Digest    string          `json:"digest"`
	Plan      rolePubPlan     `json:"plan"`
	Revision  map[string]any  `json:"revision"`
	Role      json.RawMessage `json:"role"`
}

type rolePubRecord struct {
	transitionRecord
	Binding string `json:"roleBindingDigest"`
}

type rolePubJournal struct {
	Version   int                    `json:"schemaVersion"`
	Records   []rolePubRecord        `json:"records"`
	Digest    string                 `json:"policyDigest"`
	Authority policyAuthorityBinding `json:"policyAuthority"`
	Role      json.RawMessage        `json:"role"`
}

type rolePubIDs struct {
	Version  int             `json:"schemaVersion"`
	Reserved []string        `json:"reserved"`
	Binding  json.RawMessage `json:"roleBinding"`
}

// Check the typed wire shape as well as the values. Round-tripping the
// decoded JSON trees rejects missing zero fields, case aliases, null scalars
// and numeric arrays accepted by encoding/json for base64 byte fields.
func rolePubDecode(raw []byte, limit int, dst any) error {
	if len(raw) > limit || !utf8.Valid(raw) {
		return errors.New("invalid publication owner size or UTF-8")
	}
	if err := rejectDuplicateJSON(raw); err != nil {
		return err
	}
	if err := rejectJSONSurrogates(raw); err != nil {
		return err
	}
	if err := decodeExact(raw, dst); err != nil {
		return err
	}
	encoded, err := json.Marshal(dst)
	if err != nil {
		return err
	}
	var in, out any
	if json.Unmarshal(raw, &in) != nil || json.Unmarshal(encoded, &out) != nil || !reflect.DeepEqual(in, out) {
		return errors.New("noncanonical publication owner fields")
	}
	return nil
}

func rolePubRevision(t rp.SourceTuple) map[string]any {
	return map[string]any{"kind": t.Kind, "authorityId": t.AuthorityID, "policyDigest": t.PolicyDigest,
		"currentBindingDigest": t.CurrentBindingDigest, "historyDigest": t.HistoryDigest,
		"supportDigest": rolePubNullable(t.SupportDigest), "adoptionDigest": rolePubNullable(t.AdoptionDigest)}
}

func rolePubNullable(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func rolePubClaims(c rp.Claims) map[string]any {
	return map[string]any{"exists": c.Exists, "sha256": rolePubNullable(c.SHA256)}
}

func rolePubReadState(raw []byte) (rolePubState, rp.Role, error) {
	var state rolePubState
	if err := rolePubDecode(raw, maxModuleActivationBytes, &state); err != nil {
		return state, rp.Role{}, err
	}
	role, err := rp.ParseRole(state.Role)
	if err != nil {
		return state, role, err
	}
	ack, p := role.Adoption, state.Plan
	if err := rp.ValidateRevision(ack.Source, state.Authority, role); err != nil {
		return state, role, err
	}
	if state.Version != 4 || state.Scope != "local" || state.Namespace != "" ||
		(state.Phase != "pending" && state.Phase != "ids-published" && state.Phase != "completed") ||
		!reflect.DeepEqual(state.Revision, rolePubRevision(ack.Source)) ||
		state.Digest != role.PolicyDigest() || !bytes.Equal(state.Canonical, role.History.Policies[state.Digest]) ||
		p.Root != ack.BoardRoot() || p.Head != ack.Head || p.Snapshot != ack.Snapshot ||
		p.OriginalJournal != ack.Original.Journal || p.OriginalIDs != ack.Original.IDs ||
		p.OriginalPolicy != ack.Original.Policy || p.OriginalActivation != ack.Original.Activation ||
		!reflect.DeepEqual(p.OriginalClaims, rolePubClaims(ack.Original.Claims)) ||
		bytesDigest(p.JournalTarget) != p.TargetJournal || bytesDigest(p.IDTarget) != p.TargetIDs {
		return state, role, errors.New("publication receipt differs from adoption or saved images")
	}
	if err := rolePubCheckHistory(role); err != nil {
		return state, role, err
	}
	if _, _, err := rolePubReadOwners(state, role, p.JournalTarget, p.IDTarget, true); err != nil {
		return state, role, err
	}
	return state, role, nil
}

// Read both the immutable recovery images and current completed owners. A
// completed board can acquire new card records and reservations independently.
func rolePubReadOwners(s rolePubState, role rp.Role, jraw, iraw []byte, saved bool) (rolePubJournal, rolePubIDs, error) {
	var j rolePubJournal
	var ids rolePubIDs
	if err := rolePubDecode(iraw, maxIDsBytes, &ids); err != nil {
		return j, ids, err
	}
	b, err := rp.ParseRoleBinding(ids.Binding)
	if err != nil {
		return j, ids, err
	}
	if err := b.Matches(s.Authority, role); err != nil {
		return j, ids, err
	}
	ledger, err := json.Marshal(idLedger{SchemaVersion: 2, Reserved: ids.Reserved})
	if err != nil {
		return j, ids, err
	}
	if _, err := decodeIDs(ledger); err != nil {
		return j, ids, err
	}
	if err := rolePubDecode(jraw, maxTransitionBytes, &j); err != nil {
		return j, ids, err
	}
	jr, err := rp.ParseRole(j.Role)
	if err != nil {
		return j, ids, err
	}
	if ids.Version != 5 || j.Version != 5 || j.Records == nil || j.Digest != s.Digest ||
		j.Authority != (policyAuthorityBinding{Scope: "local", AuthorityID: s.Authority}) ||
		!reflect.DeepEqual(jr, role) {
		return j, ids, errors.New("publication owners disagree")
	}
	policy, err := boardpolicy.Parse(s.Canonical)
	if err != nil || !policy.FileRolesEnabled() || len(policy.Modules()) != 0 {
		return j, ids, errors.New("unsupported role publication policy")
	}
	for _, rec := range j.Records {
		binding, ok := role.History.Bindings[rec.Binding]
		if !ok || binding.PolicyDigest != rec.PolicyDigest ||
			(rec.Kind == "pending" && (saved || rec.Binding != role.CurrentBindingDigest)) {
			return j, ids, errors.New("transition does not match retained role binding")
		}
	}
	if err := validateTransitionRecords(rolePubProjection(j, role.History), policy); err != nil {
		return j, ids, err
	}
	if !saved {
		if err := rolePubPreservesOwners(s.Plan, j, ids); err != nil {
			return j, ids, err
		}
	}
	return j, ids, nil
}

// The recovery images were validated by rolePubReadState. Current owners
// may extend them, but cannot forget reservations or replace a completion.
func rolePubPreservesOwners(plan rolePubPlan, j rolePubJournal, ids rolePubIDs) error {
	var priorIDs rolePubIDs
	var priorJournal rolePubJournal
	if err := json.Unmarshal(plan.IDTarget, &priorIDs); err != nil {
		return err
	}
	if err := json.Unmarshal(plan.JournalTarget, &priorJournal); err != nil {
		return err
	}
	for _, id := range priorIDs.Reserved {
		if _, ok := slices.BinarySearch(ids.Reserved, id); !ok {
			return errors.New("completed publication lost an ID reservation")
		}
	}
	byRequest := make(map[string]rolePubRecord, len(j.Records))
	for _, rec := range j.Records {
		byRequest[rec.RequestID] = rec
	}
	for _, prior := range priorJournal.Records {
		if !reflect.DeepEqual(byRequest[prior.RequestID], prior) {
			return errors.New("completed publication lost or changed a transition receipt")
		}
	}
	return nil
}

// Reuse the existing transition validator without persisting a second history.
func rolePubProjection(j rolePubJournal, h rp.History) transitionJournal {
	result := transitionJournal{SchemaVersion: 4, PolicyHistory: h.Policies, PolicyDigest: j.Digest, PolicyAuthority: &j.Authority, Records: make([]transitionRecord, len(j.Records))}
	for i, rec := range j.Records {
		result.Records[i] = rec.transitionRecord
	}
	return result
}

// A single publication can add only its selected binding and any policy
// or selector newly referenced by that binding. Recover the predecessor
// view for validation without persisting a duplicate history.
func rolePubCheckHistory(role rp.Role) error {
	src := role.Adoption.Source
	h := role.History
	if src.HistoryDigest != role.HistoryDigest {
		prev := rp.History{Policies: map[string][]byte{}, Selections: map[string][]byte{}, Bindings: map[string]rp.Binding{}}
		for key, b := range h.Bindings {
			if key == role.CurrentBindingDigest {
				continue
			}
			prev.Bindings[key] = b
			prev.Policies[b.PolicyDigest] = h.Policies[b.PolicyDigest]
			if b.SelectionDigest != nil {
				prev.Selections[*b.SelectionDigest] = h.Selections[*b.SelectionDigest]
			}
		}
		h = prev
	}
	mode := rp.HistoryBound
	if src.Kind == rp.SourceLegacy {
		mode = rp.HistoryLegacySource
	}
	if err := h.Validate(mode); err != nil {
		return err
	}
	if digest, err := h.Digest(); err != nil || digest != src.HistoryDigest {
		return errors.New("publication lost source history")
	}
	return h.ValidateCurrent(src.CurrentBindingDigest, src.PolicyDigest, src.Kind == rp.SourceBound)
}
