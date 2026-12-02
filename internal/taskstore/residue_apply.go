package taskstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// ResidueOutcome reports paths removed by one residue apply. Warnings include
// skipped paths and symlink leaves. An error means a refusal before any
// deletion, or a partial deletion that must not be widened.
type ResidueOutcome struct {
	Removed  []string
	Warnings []BoardWarning
}

var errResidueSkip = errors.New("residue skip")

// ApplyResidue deletes empty directories and zero-byte role-less .gitkeep
// files on an adopted board. The caller must already have refused an
// unresolved runtime execution and must hold no board lock. This function
// takes the board lock itself. An unadopted board returns before that lock
// is created.
func ApplyResidue(dir string) (ResidueOutcome, error) {
	policy, err := ReadActivePolicy(dir)
	if err != nil {
		return ResidueOutcome{}, err
	}
	if !policy.FileRolesEnabled() {
		return ResidueOutcome{}, errors.New("cleanup --residue --apply requires an adopted file-role board")
	}
	r, err := openBoard(dir)
	if err != nil {
		return ResidueOutcome{}, err
	}
	defer r.Close()
	unlock, err := lock(r)
	if err != nil {
		return ResidueOutcome{}, err
	}
	defer func() { _ = unlock() }()
	policy, err = policyForBoard(r)
	if err != nil {
		return ResidueOutcome{}, err
	}
	if !policy.FileRolesEnabled() {
		return ResidueOutcome{}, errors.New("cleanup --residue --apply requires an adopted file-role board")
	}
	return removeResidue(r, policy)
}

func removeResidue(r *os.Root, policy boardpolicy.Policy) (ResidueOutcome, error) {
	if !policy.FileRolesEnabled() {
		return ResidueOutcome{}, errors.New("cleanup --residue --apply requires an adopted file-role board")
	}
	plan, err := boardfiles.ResidueRoot(r, policy)
	if err != nil {
		return ResidueOutcome{}, err
	}
	out := ResidueOutcome{}
	for _, warning := range plan.Warnings {
		out.Warnings = append(out.Warnings, BoardWarning{Path: warning.Path, Cause: warning.Cause})
	}
	if plan.Refuse != "" {
		return out, residueRefusal(plan.Refuse)
	}
	targets := append(append([]string{}, plan.Files...), plan.Dirs...)
	for _, rel := range targets {
		if err := residueAncestors(r, rel); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return out, residueRefusal(err.Error())
		}
	}
	failures := removeResiduePaths(r, plan.Files, plan.Dirs, &out)
	if len(failures) == 0 {
		return out, nil
	}
	return out, fmt.Errorf("cleanup residue removed %s; left %s", joinResidue(out.Removed), strings.Join(failures, "; "))
}

func removeResiduePaths(r *os.Root, files, dirs []string, out *ResidueOutcome) []string {
	var failures []string
	for _, rel := range files {
		if err := removeResidueGitkeep(r, rel); err != nil {
			noteResidue(out, rel, err, &failures)
			continue
		}
		out.Removed = append(out.Removed, rel)
	}
	for _, rel := range dirs {
		if err := removeResidueDir(r, rel); err != nil {
			noteResidue(out, rel, err, &failures)
			continue
		}
		out.Removed = append(out.Removed, rel)
	}
	return failures
}

func noteResidue(out *ResidueOutcome, rel string, err error, failures *[]string) {
	if errors.Is(err, errResidueSkip) {
		out.Warnings = append(out.Warnings, BoardWarning{Path: rel, Cause: strings.TrimPrefix(err.Error(), errResidueSkip.Error()+": ")})
		return
	}
	*failures = append(*failures, rel+": "+err.Error())
}

func removeResidueGitkeep(r *os.Root, rel string) error {
	if path.Base(rel) != ".gitkeep" {
		return skipResidue("path is no longer a zero-byte .gitkeep")
	}
	info, err := r.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return skipResidue("path disappeared")
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return skipResidue("symlink is not followed")
	}
	if !info.Mode().IsRegular() || info.Size() != 0 {
		return skipResidue("path is no longer a zero-byte .gitkeep")
	}
	if err := r.Remove(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return skipResidue("path disappeared")
		}
		return err
	}
	return nil
}

func removeResidueDir(r *os.Root, rel string) error {
	if rel == "" || rel == "." {
		return skipResidue("board root is not removable")
	}
	info, err := r.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return skipResidue("path disappeared")
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return skipResidue("symlink is not followed")
	}
	if !info.IsDir() {
		return skipResidue("path is no longer an empty directory")
	}
	if err := r.Remove(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return skipResidue("path disappeared")
		}
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
			return skipResidue("directory is not empty")
		}
		return err
	}
	return nil
}

func residueAncestors(r *os.Root, rel string) error {
	parts := strings.Split(rel, "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		info, err := r.Lstat(dir)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("intermediate symlink: %s", dir)
		}
		if !info.IsDir() {
			return fmt.Errorf("intermediate component is not a directory: %s", dir)
		}
	}
	return nil
}

func skipResidue(cause string) error {
	return fmt.Errorf("%w: %s", errResidueSkip, cause)
}

func joinResidue(paths []string) string {
	if len(paths) == 0 {
		return "nothing"
	}
	return strings.Join(paths, ", ")
}
