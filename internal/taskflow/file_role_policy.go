package taskflow

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

// ActiveBoardPolicy resolves the policy from the board's journal-bound
// authority. It never treats a tracked policy file as permission by itself.
// A repository without a task directory retains the legacy empty-board read
// behaviour; a present board whose authority cannot be checked is an error.
func ActiveBoardPolicy(root string) (boardpolicy.Policy, error) {
	tasksDir, err := ResolveTasksDir()
	if err != nil {
		return boardpolicy.Policy{}, err
	}
	return activeBoardPolicyAt(root, tasksDir)
}

func activeBoardPolicyAt(root, tasksDir string) (boardpolicy.Policy, error) {
	board := filepath.Join(root, tasksDir)
	if _, err := os.Lstat(board); errors.Is(err, fs.ErrNotExist) {
		return boardpolicy.Default(), nil
	} else if err != nil {
		return boardpolicy.Policy{}, fmt.Errorf("inspect task-board directory: %w", err)
	}
	policy, err := taskstore.ReadActivePolicy(board)
	if err != nil {
		return boardpolicy.Policy{}, fmt.Errorf("read active task-board policy: %w", err)
	}
	return policy, nil
}

// Keep the selected board, receipt profile and policy together until all
// reads finish. Never return partial findings after a failed owner recheck.
type currentBoardView struct {
	dir          string
	policy       boardpolicy.Policy
	skipReceipts bool
}

func readCurrentBoard[T any](root string, read func(currentBoardView) (T, error)) (T, error) {
	var result, zero T
	dir, err := ResolveTasksDir()
	if err != nil {
		return zero, err
	}
	board := filepath.Join(root, dir)
	if _, err := os.Lstat(board); errors.Is(err, fs.ErrNotExist) {
		return read(currentBoardView{dir: dir, policy: boardpolicy.Default()})
	} else if err != nil {
		return zero, fmt.Errorf("inspect task-board directory: %w", err)
	}
	err = taskstore.WithCurrentPolicy(board, func(policy boardpolicy.Policy, profile receiptpath.Profile) error {
		var readErr error
		result, readErr = read(currentBoardView{dir: dir, policy: policy, skipReceipts: profile.Selected()})
		return readErr
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}
