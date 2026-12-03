package taskstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"syscall"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// pruneEmptyParents removes dir and then each empty ancestor, stopping at the
// board root. A nonempty directory stays. Symlinks are not removed.
func pruneEmptyParents(r *os.Root, dir string, policy boardpolicy.Policy) []BoardWarning {
	var warnings []BoardWarning
	for dir != "" && dir != "." {
		if boardfiles.ResidueKept(dir, policy) {
			return warnings
		}
		info, err := r.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			dir = path.Dir(dir)
			continue
		}
		if err != nil {
			warnings = append(warnings, BoardWarning{Path: dir, Cause: err.Error()})
			return warnings
		}
		if info.Mode()&os.ModeSymlink != 0 {
			warnings = append(warnings, BoardWarning{Path: dir, Cause: "symlink is not followed"})
			return warnings
		}
		if !info.IsDir() {
			return warnings
		}
		if err := r.Remove(dir); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				dir = path.Dir(dir)
				continue
			}
			if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
				return warnings
			}
			warnings = append(warnings, BoardWarning{Path: dir, Cause: err.Error()})
			return warnings
		}
		dir = path.Dir(dir)
	}
	return warnings
}

func residueRefusal(cause string) error {
	return fmt.Errorf("cleanup residue refused: %s", cause)
}
