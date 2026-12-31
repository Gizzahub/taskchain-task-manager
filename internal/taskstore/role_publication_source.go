package taskstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

type rolePubSource struct {
	tuple    rp.SourceTuple
	history  rp.History
	records  []rolePubRecord
	reserved []string
}

// The legacy reader owns all version 1/2 activation checks. Never send a
// partially published set through it, or treat an unreadable owner as absent.
func rolePubLoadSource(r *os.Root, f rolePubFiles) (rolePubSource, error) {
	var src rolePubSource
	var header struct {
		Version int `json:"schemaVersion"`
	}
	if err := json.Unmarshal(f.activation, &header); err != nil {
		return src, err
	}
	if header.Version == 4 {
		s, role, err := rolePubReadState(f.activation)
		if err != nil {
			return src, err
		}
		if s.Phase != "completed" || !bytes.Equal(f.policy, s.Canonical) {
			return src, errors.New("role source is pending or missing its policy")
		}
		if err := verifyBoardHandle(r, s.Plan.Root); err != nil {
			return src, err
		}
		j, ids, err := rolePubReadOwners(s, role, f.journal, f.ids, false)
		if err != nil {
			return src, err
		}
		src.tuple, err = role.SourceTuple(s.Authority)
		src.history, src.records, src.reserved = role.History, j.Records, ids.Reserved
		return src, err
	}
	if header.Version != 1 && header.Version != 2 {
		return src, errors.New("unsupported source activation")
	}
	j, err := loadTransitions(r)
	if err != nil {
		return src, err
	}
	if j.SchemaVersion != 4 || j.BundleProtocol != 0 || j.StorageProtocol != 0 || j.PolicyAuthority == nil || j.PolicyAuthority.Scope != "local" || j.PolicyAuthority.Namespace != "" {
		return src, errors.New("requires a local journal4 without storage or bundle protocol")
	}
	p, err := boardpolicy.Parse(f.policy)
	if err != nil || len(p.Modules()) != 0 {
		return src, errors.New("invalid or modular source policy")
	}
	ids, err := decodeIDs(f.ids)
	if err != nil || ids.SchemaVersion != 2 {
		return src, errors.New("requires local IDs2")
	}
	h, current, digest, err := rp.LegacySourceHistory(slices.Collect(maps.Values(j.PolicyHistory)), j.PolicyDigest)
	if err != nil {
		return src, err
	}
	src.history, src.reserved = h, ids.Reserved
	src.tuple = rp.SourceTuple{Kind: rp.SourceLegacy, AuthorityID: j.PolicyAuthority.AuthorityID, PolicyDigest: j.PolicyDigest, HistoryDigest: digest, CurrentBindingDigest: current}
	src.records = make([]rolePubRecord, len(j.Records))
	for i, rec := range j.Records {
		if rec.Kind != "completed" || h.Policies[rec.PolicyDigest] == nil {
			return src, errors.New("legacy record lacks a completed historical binding")
		}
		digest, err := rp.UnselectedBinding(rec.PolicyDigest).Digest()
		if err != nil {
			return src, err
		}
		src.records[i] = rolePubRecord{rec, digest}
	}
	return src, nil
}

func rolePubExtend(src rp.History, canonical []byte, sel rp.Selector) (rp.History, rp.Target, error) {
	var target rp.Target
	h := rp.History{Policies: maps.Clone(src.Policies), Selections: maps.Clone(src.Selections), Bindings: maps.Clone(src.Bindings)}
	raw, err := sel.Canonical()
	if err != nil {
		return h, target, err
	}
	target.PolicyDigest = bytesDigest(canonical)
	target.SelectionDigest, err = sel.Digest()
	if err != nil {
		return h, target, err
	}
	b := rp.SelectedBinding(target.PolicyDigest, target.SelectionDigest)
	target.BindingDigest, err = b.Digest()
	if err != nil {
		return h, target, err
	}
	h.Policies[target.PolicyDigest] = canonical
	h.Selections[target.SelectionDigest] = raw
	h.Bindings[target.BindingDigest] = b
	if err := rp.ValidateHistoryExtension(src, h); err != nil {
		return h, target, err
	}
	if err := h.Validate(rp.HistoryBound); err != nil {
		return h, target, err
	}
	target.HistoryDigest, err = h.Digest()
	return h, target, err
}

func rolePubHistoryWire(h rp.History) (map[string]any, error) {
	bindings := make(map[string]json.RawMessage, len(h.Bindings))
	for digest, b := range h.Bindings {
		raw, err := b.Canonical()
		if err != nil {
			return nil, err
		}
		bindings[digest] = raw
	}
	return map[string]any{"version": 1, "policies": h.Policies, "selections": h.Selections, "bindings": bindings}, nil
}

func rolePubPrepare(r *os.Root, f rolePubFiles, raw []byte) (rolePubState, error) {
	var s rolePubState
	t, err := rp.ParseTransport(raw)
	if err != nil {
		return s, err
	}
	// A repeated completed request returns the original generation, even
	// if reservations have advanced since its saved recovery image.
	var header struct {
		Version int `json:"schemaVersion"`
	}
	if err := json.Unmarshal(f.activation, &header); err != nil {
		return s, err
	}
	if header.Version == 4 {
		prior, role, err := rolePubReadState(f.activation)
		if err != nil {
			return s, err
		}
		if prior.Phase != "completed" {
			return s, errors.New("pending role publication requires explicit recovery")
		}
		id, err := t.Ack.Digest()
		if err != nil {
			return s, err
		}
		if id == role.AdoptionDigest {
			return prior, nil
		}
	}
	src, err := rolePubLoadSource(r, f)
	if err != nil {
		return s, err
	}
	if !src.tuple.Equal(t.Source) || !t.Original.Equal(f.rolePubOriginal()) {
		return s, errors.New("publication source changed")
	}
	p, err := boardpolicy.Parse(t.Policy)
	if err != nil || !p.FileRolesEnabled() || len(p.Modules()) != 0 {
		return s, errors.New("requires a file-role policy without modules")
	}
	canonical, err := p.Canonical()
	if err != nil {
		return s, err
	}
	h, target, err := rolePubExtend(src.history, canonical, t.Selector)
	if err != nil {
		return s, err
	}
	if target != t.Ack.Target {
		return s, errors.New("acknowledgement does not cover the exact history extension")
	}
	history, err := rolePubHistoryWire(h)
	if err != nil {
		return s, err
	}
	adoption, err := t.Ack.Digest()
	if err != nil {
		return s, err
	}
	// Retain the accepted evidence, never synthesize a report or a new ack.
	var wire struct {
		Support json.RawMessage `json:"support"`
		Ack     json.RawMessage `json:"ack"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return s, err
	}
	role, err := json.Marshal(map[string]any{"protocol": 1, "history": history, "historyDigest": target.HistoryDigest,
		"currentBindingDigest": target.BindingDigest, "support": wire.Support, "supportDigest": t.Ack.SupportDigest,
		"adoption": wire.Ack, "adoptionDigest": adoption})
	if err != nil {
		return s, err
	}
	id, err := newPolicyAuthorityID()
	if err != nil {
		return s, err
	}
	j := rolePubJournal{5, src.records, target.PolicyDigest, policyAuthorityBinding{AuthorityID: id, Scope: "local"}, role}
	journal, err := json.Marshal(j)
	if err != nil {
		return s, err
	}
	binding, err := json.Marshal(map[string]any{"protocol": 1, "authorityId": id, "currentBindingDigest": target.BindingDigest,
		"historyDigest": target.HistoryDigest, "supportDigest": t.Ack.SupportDigest, "adoptionDigest": adoption})
	if err != nil {
		return s, err
	}
	ids, err := json.Marshal(rolePubIDs{5, src.reserved, binding})
	if err != nil {
		return s, err
	}
	plan := rolePubPlan{Root: t.Ack.BoardRoot(), Head: t.Ack.Head, Snapshot: t.Ack.Snapshot,
		OriginalJournal: t.Original.Journal, OriginalActivation: t.Original.Activation, OriginalPolicy: t.Original.Policy,
		OriginalIDs: t.Original.IDs, OriginalClaims: rolePubClaims(t.Original.Claims), TargetJournal: bytesDigest(journal),
		TargetIDs: bytesDigest(ids), IDTarget: ids, JournalTarget: journal}
	s = rolePubState{4, "pending", id, "local", "", canonical, target.PolicyDigest, plan, rolePubRevision(t.Source), role}
	return s, nil
}
