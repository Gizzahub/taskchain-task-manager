package taskflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// BatchProposalSchema is the only proposal format CheckBatchProposal reads.
const BatchProposalSchema = "task-batch-proposal/1"

const maxBatchProposalDepth = 16

// BatchProposal groups existing cards into ordered units and moves the unmet
// criteria of partial cards to new or existing ones. It is an input document:
// nothing here is stored or treated as permission to run or write.
type BatchProposal struct {
	Schema     string            `json:"schema"`
	Cards      []BatchCard       `json:"cards"`
	Units      []BatchUnit       `json:"units"`
	Excluded   []BatchUnplaced   `json:"excluded"`
	Unresolved []BatchUnplaced   `json:"unresolved"`
	Residual   []ResidualSource  `json:"residual"`
	NewCards   []ResidualNewCard `json:"newCards"`
}

// BatchBoundary holds the values every member of one unit must share. The
// optional ones are pointers because declaring a value on only some members is
// itself a difference.
type BatchBoundary struct {
	Repository string  `json:"repository"`
	Target     string  `json:"target"`
	Permission *string `json:"permission"`
	Recovery   *string `json:"recovery"`
}

// BatchCard is one input card with its declared boundary.
type BatchCard struct {
	ID string `json:"id"`
	BatchBoundary
}

// BatchEvidence quotes one card verbatim.
type BatchEvidence struct {
	Card  string `json:"card"`
	Quote string `json:"quote"`
}

// BatchUnit lists its cards in execution order; units are ordered too.
type BatchUnit struct {
	Label      string          `json:"label"`
	Cards      []string        `json:"cards"`
	Acceptance string          `json:"acceptance"`
	Evidence   []BatchEvidence `json:"evidence"`
}

// BatchUnplaced accounts for an input card that no unit schedules.
type BatchUnplaced struct {
	Card   string `json:"card"`
	Reason string `json:"reason"`
}

// ResidualSource accounts for every completion criterion of one partial card.
type ResidualSource struct {
	ID string `json:"id"`
	BatchBoundary
	Criteria []ResidualCriterion `json:"criteria"`
}

// Residual criterion states.
const (
	ResidualSatisfied = "satisfied"
	ResidualAssigned  = "assigned"
	ResidualLinked    = "linked"
)

// ResidualCriterion places the Index-th criterion (from 1) of its source. To
// names a new card label when assigned and an existing card ID when linked.
type ResidualCriterion struct {
	Index int    `json:"index"`
	State string `json:"state"`
	To    string `json:"to"`
}

// ResidualNewCard is a card the proposal asks a board writer to create.
type ResidualNewCard struct {
	Label      string          `json:"label"`
	Acceptance string          `json:"acceptance"`
	Evidence   []BatchEvidence `json:"evidence"`
}

// batchProposalFields is every spelling the schema uses. encoding/json matches
// names case-insensitively, so an exact check has to happen on the tokens.
var batchProposalFields = map[string]bool{
	"schema": true, "cards": true, "units": true, "excluded": true,
	"unresolved": true, "residual": true, "newCards": true,
	"id": true, "repository": true, "target": true, "permission": true,
	"recovery": true, "label": true, "acceptance": true, "evidence": true,
	"card": true, "quote": true, "reason": true, "criteria": true,
	"index": true, "state": true, "to": true,
}

// ParseBatchProposal decodes one strict proposal document. Problems of form
// are errors here; everything that needs the board is a violation later.
func ParseBatchProposal(raw []byte) (*BatchProposal, error) {
	tokens := json.NewDecoder(bytes.NewReader(raw))
	if err := checkProposalValue(tokens, 0); err != nil {
		return nil, fmt.Errorf("parse batch proposal: %w", err)
	}
	if _, err := tokens.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse batch proposal: unexpected data after the document")
	}
	// The schema is judged first so a newer format is reported as such rather
	// than as an unknown field.
	var header struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, fmt.Errorf("parse batch proposal: %w", err)
	}
	if header.Schema != BatchProposalSchema {
		return nil, fmt.Errorf("parse batch proposal: unsupported schema %q (want %q)", header.Schema, BatchProposalSchema)
	}
	var proposal BatchProposal
	typed := json.NewDecoder(bytes.NewReader(raw))
	typed.DisallowUnknownFields()
	if err := typed.Decode(&proposal); err != nil {
		return nil, fmt.Errorf("parse batch proposal: %w", err)
	}
	if len(proposal.Cards) == 0 && len(proposal.Residual) == 0 {
		return nil, errors.New("parse batch proposal: needs at least one entry in cards or residual")
	}
	for _, source := range proposal.Residual {
		for _, criterion := range source.Criteria {
			switch criterion.State {
			case ResidualSatisfied, ResidualAssigned, ResidualLinked:
			default:
				return nil, fmt.Errorf("parse batch proposal: %s criterion %d has unknown state %q (valid: satisfied, assigned, linked)", source.ID, criterion.Index, criterion.State)
			}
		}
	}
	return &proposal, nil
}

func checkProposalValue(dec *json.Decoder, depth int) error {
	if depth > maxBatchProposalDepth {
		return fmt.Errorf("nesting exceeds %d levels", maxBatchProposalDepth)
	}
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return errors.New("null is not allowed; omit the field")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		if delim == '{' {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, _ := key.(string)
			if !batchProposalFields[name] {
				return fmt.Errorf("unknown field %q", name)
			}
			if seen[name] {
				return fmt.Errorf("duplicate field %q", name)
			}
			seen[name] = true
		}
		if err := checkProposalValue(dec, depth+1); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}
