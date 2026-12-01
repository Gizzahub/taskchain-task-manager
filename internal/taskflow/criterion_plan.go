package taskflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"time"
)

// CriterionPlan identifies requirements in one committed card. It is not an
// authorization or an execution result.
type CriterionPlan struct {
	Version  int                 `json:"version"`
	Commit   string              `json:"commit"`
	Tree     string              `json:"tree"`
	CardID   string              `json:"cardId"`
	CardPath string              `json:"cardPath"`
	Criteria []SelectedCriterion `json:"criteria"`
}

// SelectedCriterion identifies one unchecked machine criterion.
type SelectedCriterion struct {
	Digest string `json:"digest"`
	Text   string `json:"text"`
}

// PlanCriteria reads a full commit OID with replacement objects and lazy
// fetch disabled. An optional digest restricts the result to one criterion.
func PlanCriteria(ctx context.Context, root, board, commit, cardID, digest string) (CriterionPlan, error) {
	kind, number, valid := parseCanonicalTaskID(cardID)
	if !valid || number < 1 {
		return CriterionPlan{}, fmt.Errorf("invalid canonical card ID %q", cardID)
	}
	if !captureOID(commit) {
		return CriterionPlan{}, fmt.Errorf("a full commit OID is required")
	}
	if digest != "" && !validCriterionDigest(digest) {
		return CriterionPlan{}, fmt.Errorf("criterion digest must be 64 lowercase hexadecimal characters")
	}
	if err := captureBoardPath(board); err != nil {
		return CriterionPlan{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	binding, err := newCaptureBinding(ctx, root)
	if err != nil {
		return CriterionPlan{}, err
	}
	resolved, err := captureGit(ctx, binding.root, 256, "rev-parse", "--verify", "--end-of-options", commit+"^{commit}")
	if err != nil {
		return CriterionPlan{}, err
	}
	if strings.TrimSpace(string(resolved)) != commit {
		return CriterionPlan{}, fmt.Errorf("OID does not identify the commit directly")
	}
	tree, leaves, err := captureBoardTree(ctx, binding.root, board, commit)
	if err != nil {
		return CriterionPlan{}, err
	}
	var candidates []captureLeaf
	for _, leaf := range leaves {
		if criterionPlanCardPath(leaf.name) {
			candidates = append(candidates, leaf)
		}
	}
	entries, err := captureBlobs(ctx, binding.root, candidates)
	if err != nil {
		return CriterionPlan{}, err
	}
	var selected *Card
	for _, entry := range entries {
		if !entry.Mode.IsRegular() {
			return CriterionPlan{}, fmt.Errorf("card path is not a regular file: %s", entry.Path)
		}
		card := ParseCard(entry.Path, entry.Data)
		cardKind, cardNumber, ok := parseCanonicalTaskID(card.ID)
		if !ok || kind != cardKind || number != cardNumber {
			continue
		}
		if selected != nil {
			return CriterionPlan{}, fmt.Errorf("ambiguous card ID %s", cardID)
		}
		selected = card
	}
	if selected == nil {
		return CriterionPlan{}, fmt.Errorf("no live card matches %s at %s", cardID, commit)
	}
	if err := binding.verify(ctx, false); err != nil {
		return CriterionPlan{}, err
	}
	plan := CriterionPlan{
		Version: 1, Commit: commit, Tree: tree,
		CardID:   fmt.Sprintf("%s-%03d", strings.SplitN(cardID, "-", 2)[0], number),
		CardPath: path.Join(board, selected.TasksRel),
	}
	plan.Criteria, err = selectUncheckedCriteria(plan.CardID, selected.Body, digest)
	if err != nil {
		return CriterionPlan{}, err
	}
	return plan, nil
}

func criterionPlanCardPath(rel string) bool {
	for _, part := range strings.Split(path.Dir(rel), "/") {
		if IsStorageDir(part) || part == "evidence" || part == ".ce" || part == ".git" {
			return false
		}
	}
	switch strings.ToLower(path.Base(rel)) {
	case "readme.md", "index.md", "template.md":
		return false
	}
	return path.Ext(rel) == ".md"
}

func validCriterionDigest(digest string) bool {
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == sha256.Size && digest == strings.ToLower(digest)
}

func selectUncheckedCriteria(cardID, body, wanted string) ([]SelectedCriterion, error) {
	var selected []SelectedCriterion
	seen := map[string]bool{}
	for _, criterion := range criterionLines(body) {
		if criterion.Checked || criterion.deferred || strings.TrimSpace(criterion.Command) == "" {
			continue
		}
		// The versioned prefix, canonical ID and NUL separators keep the
		// digest independent of a card move or a change in line numbers.
		sum := sha256.Sum256([]byte("taskchain:criterion:v1\x00" + cardID + "\x00" + criterion.Text))
		digest := hex.EncodeToString(sum[:])
		if wanted != "" && wanted != digest {
			continue
		}
		if seen[digest] {
			return nil, fmt.Errorf("ambiguous criterion digest %s", digest)
		}
		seen[digest] = true
		selected = append(selected, SelectedCriterion{Digest: digest, Text: criterion.Text})
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no matching unchecked machine criterion in %s", cardID)
	}
	return selected, nil
}
