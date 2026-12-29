package taskstore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/gitclaim"
	"github.com/Gizzahub/taskchain-task-manager/internal/outputvocab"
)

const gitLeaseFile = ".task-manager-git-lease"
const clientFile = ".task-manager-git-client"

// Require agreement between the board and the caller. Board content alone
// must never turn a local command into a network write.
func (req ClaimRequest) checkMode(r *os.Root) error {
	info, err := r.Lstat(gitLeaseFile)
	if errors.Is(err, fs.ErrNotExist) {
		if _, clientErr := r.Lstat(clientFile); !errors.Is(clientErr, fs.ErrNotExist) {
			return errors.New("Git lease declaration missing for an enrolled board")
		}
		if req.GitLease != "" {
			return errors.New("board has no Git lease declaration")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 65 {
		return errors.New("invalid Git lease declaration")
	}
	data, err := r.ReadFile(gitLeaseFile)
	if err != nil {
		return err
	}
	if req.GitLease == "" || strings.TrimSuffix(string(data), "\n") != req.GitLease {
		return errors.New("board requires --git-lease matching its declaration")
	}
	return nil
}

func (req ClaimRequest) remote(r *os.Root, action gitclaim.Action) error {
	if req.GitLease == "" {
		return nil
	}
	pin, err := gitclaim.OriginPin(r.Name(), req.GitLease)
	if err != nil {
		return err
	}
	client, err := claimClient(r, pin, action == gitclaim.Acquire)
	if err != nil {
		return err
	}
	return gitclaim.Apply(r.Name(), req.GitLease, pin, req.ID, req.Owner+"\x00"+client, req.Token, action)
}

func (req ClaimRequest) verifyHeld(r *os.Root, record ClaimRecord) (ClaimRecord, error) {
	if err := req.remote(r, gitclaim.Verify); err != nil {
		return ClaimRecord{}, err
	}
	return record, nil
}

// Reserve on the remote before issuing local permission. A failed local
// publication never compensates by blindly undoing a confirmed reservation.
func (req ClaimRequest) reserve(r *os.Root, ledger claimsLedger) (ClaimRecord, error) {
	record := ClaimRecord{ID: req.ID, Owner: req.Owner, Token: req.Token, Status: outputvocab.ClaimHeld}
	ledger.Records = append(ledger.Records, record)
	if err := ensureReleaseCapacity(ledger); err != nil {
		return ClaimRecord{}, err
	}
	if err := req.remote(r, gitclaim.Acquire); err != nil {
		return ClaimRecord{}, err
	}
	if err := saveClaims(r, ledger); err != nil {
		if req.GitLease != "" {
			return ClaimRecord{}, fmt.Errorf("remote reservation held; retry claim or release with the same inputs: %w", err)
		}
		return ClaimRecord{}, err
	}
	return record, nil
}

// Revoke local permission before another clone can take the reservation.
// A retry must reconcile origin even when the local release already landed.
func (req ClaimRequest) releaseRemote(r *os.Root) (ClaimRecord, error) {
	if err := req.remote(r, gitclaim.Release); err != nil {
		return ClaimRecord{}, err
	}
	return ClaimRecord{ID: req.ID, Owner: req.Owner, Token: req.Token, Status: outputvocab.ClaimReleased}, nil
}

// The local client ID distinguishes clones even when a user accidentally
// reuses an owner and retry token. It must not follow the board through Git.
func claimClient(r *os.Root, pin string, create bool) (string, error) {
	info, err := r.Lstat(clientFile)
	if errors.Is(err, fs.ErrNotExist) && create {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(nonce[:])
		tmp, err := stage(r, []byte(pin+" "+id))
		if err != nil {
			return "", err
		}
		if err := r.Rename(tmp, clientFile); err != nil {
			return "", errors.Join(err, r.Remove(tmp))
		}
		return id, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(pin)+33) {
		return "", errors.New("invalid Git claim client")
	}
	raw, err := r.ReadFile(clientFile)
	if err != nil {
		return "", err
	}
	prior, id, ok := strings.Cut(string(raw), " ")
	if !ok || prior != pin || !claimToken.MatchString(id) {
		return "", errors.New("Git claim client does not match this board and origin")
	}
	return id, nil
}
