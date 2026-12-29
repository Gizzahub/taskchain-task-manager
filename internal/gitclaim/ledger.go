// Package gitclaim coordinates opt-in card reservations across Git clones.
// Each successful mutation appends one commit with a canonical ledger snapshot.
package gitclaim

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
)

const maxLedger = 1 << 20

type ledger struct {
	Board   string           `json:"board"`
	Version int              `json:"version"`
	Claims  map[string]entry `json:"claims"`
}

type entry struct {
	Card     string `json:"card"`
	Request  string `json:"request"`
	Released bool   `json:"released"`
}

var digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func decode(raw []byte, board string) (ledger, error) {
	var l ledger
	invalid := errors.New("invalid remote claim ledger")
	if len(raw) > maxLedger || json.Unmarshal(raw, &l) != nil || l.Board != board || l.Version != 1 || l.Claims == nil {
		return ledger{}, invalid
	}
	// Reject unknown fields, duplicate keys, and noncanonical records.
	encoded, err := json.Marshal(l)
	if err != nil || !bytes.Equal(encoded, raw) {
		return ledger{}, invalid
	}
	held := map[string]bool{}
	for token, e := range l.Claims {
		id, err := cardid.Parse(e.Card)
		if err != nil || id.Prefix != "TASK" || id.Key() != e.Card || !digestPattern.MatchString(token) || !digestPattern.MatchString(e.Request) {
			return ledger{}, invalid
		}
		if !e.Released {
			if held[e.Card] {
				return ledger{}, invalid
			}
			held[e.Card] = true
		}
	}
	return l, nil
}

type Action int

const (
	Acquire Action = iota
	Verify
	Release
)

func (l ledger) update(id, owner, token string, action Action) (bool, error) {
	card, err := cardid.Parse(id)
	if err != nil || card.Prefix != "TASK" {
		return false, errors.New("invalid claim ID")
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	request := fmt.Sprintf("%x", sha256.Sum256([]byte(id+"\x00"+owner+"\x00"+token)))
	if prior, ok := l.Claims[key]; ok {
		if prior.Card != card.Key() || prior.Request != request {
			return false, errors.New("remote claim token already used")
		}
		if action == Release {
			if prior.Released {
				return false, nil
			}
			prior.Released = true
			l.Claims[key] = prior
			return true, nil
		}
		if prior.Released {
			return false, errors.New("remote claim already released")
		}
		return false, nil
	}
	if action != Acquire {
		return false, errors.New("matching remote claim not found")
	}
	for _, prior := range l.Claims {
		if !prior.Released && prior.Card == card.Key() {
			return false, fmt.Errorf("task %s is already claimed on origin", id)
		}
	}
	l.Claims[key] = entry{Card: card.Key(), Request: request}
	return true, nil
}
