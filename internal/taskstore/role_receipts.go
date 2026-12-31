package taskstore

import (
	"errors"
	"fmt"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
)

// Keep reviewed references pinned to a single card anchor. This admission
// does not grant a verdict or replace the separate digest checks.
func (w *roleWriter) admitReceipts(entries []Entry) error {
	for _, entry := range entries {
		raw, err := readTransitionCard(w.root, entry.Path)
		if err != nil {
			return err
		}
		if err := w.admitCardReceipt(raw, entry.Card.ID); err != nil {
			return fmt.Errorf("%s: quality-review-receipt: %w", entry.Path, err)
		}
	}
	return nil
}

func (w *roleWriter) admitCardReceipt(raw []byte, id string) (err error) {
	ref, err := card.ReviewReceiptPath(raw)
	if err != nil || ref == "" {
		return err
	}
	profile := w.profile()
	if profile.Base == "section-9" && profile.Amendment == "none" {
		// Prior to the amendment the in-board path is repository-relative.
		var ok bool
		ref, ok = strings.CutPrefix(ref, w.shared.location.Board+"/")
		if !ok {
			return errors.New("expected repository-relative board receipt")
		}
	}
	if err := receiptpath.AdmitReviewPath(profile, id, ref); err != nil {
		return err
	}
	if profile.Base == "section-9" {
		ref = w.shared.location.Board + "/" + ref
	}
	verify, err := boardfiles.BindReceipt(w.shared.location.Repository, ref)
	if err != nil {
		return err
	}
	w.receipts = append(w.receipts, verify)
	return nil
}
