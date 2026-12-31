package boardstate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
)

// External opens an existing, worktree-local owner directory, never creating
// one. Once the board key exists, missing files are damage, not a legacy board.
func External(loc *githistory.BoardLocation) (root *os.Root, err error) {
	if loc == nil {
		return nil, nil
	}
	r, err := os.OpenRoot(loc.GitDirectory)
	if err != nil {
		return nil, err
	}
	for _, part := range []string{"taskchain-task-manager", "boards", loc.NamespaceKey} {
		st, err := r.Lstat(part)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, r.Close()
		}
		if err != nil || !st.IsDir() {
			return nil, errors.Join(err, fmt.Errorf("unsafe role state component %q", part), r.Close())
		}
		child, err := r.OpenRoot(part)
		if err != nil {
			return nil, errors.Join(err, r.Close())
		}
		got, err := child.Stat(".")
		if err = errors.Join(err, r.Close()); err != nil || !os.SameFile(st, got) {
			return nil, errors.Join(err, errors.New("role state component changed"), child.Close())
		}
		r = child
	}
	return r, nil
}

// RejectExternal is also called under the namespace lock by legacy writers.
func RejectExternal(loc *githistory.BoardLocation) error {
	r, err := External(loc)
	if err != nil || r == nil {
		return err
	}
	return errors.Join(errors.New("runtime writer unavailable on an external role board"), r.Close())
}

// CheckUnboundWriter only denies access. A partial publication or unreadable
// owner must never grant a runtime route.
func CheckUnboundWriter(dir string) (err error) {
	loc, err := githistory.LocateBoardMetadata(context.Background(), dir)
	if err != nil {
		return err
	}
	if err := RejectExternal(loc); err != nil {
		return err
	}
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !st.IsDir() {
		return errors.Join(err, errors.New("unsafe board root"))
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	pinned, err := r.Stat(".")
	if err != nil || !os.SameFile(st, pinned) {
		return errors.New("board directory changed")
	}
	for _, owner := range []struct {
		name    string
		limit   int64
		version int
	}{
		{".task-manager-policy-activation.json", 4 << 20, 4}, {".task-manager-ids.json", 1 << 20, 5}, {".task-manager-transitions.json", 8 << 20, 5},
	} {
		st, err := r.Lstat(owner.name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() || st.Size() > owner.limit {
			return errors.Join(err, errors.New("invalid board owner"))
		}
		f, err := r.Open(owner.name)
		if err != nil {
			return err
		}
		opened, statErr := f.Stat()
		raw, readErr := io.ReadAll(io.LimitReader(f, owner.limit+1))
		if err := errors.Join(statErr, readErr, f.Close()); err != nil || !os.SameFile(st, opened) || int64(len(raw)) != st.Size() {
			return errors.Join(err, errors.New("board owner changed"))
		}
		var h struct {
			Version int `json:"schemaVersion"`
		}
		if err := json.Unmarshal(raw, &h); err != nil {
			return err
		}
		if h.Version >= owner.version {
			return errors.New("runtime writer unavailable on a role board")
		}
	}
	return nil
}
