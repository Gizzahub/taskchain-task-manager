package boardfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardstate"
)

// Warning is one residue observation that did not delete a path.
// Path is relative to the task directory and uses slash separators.
type Warning struct {
	Path  string
	Cause string
}

// ResidueList is a read-only list of empty directories and zero-byte .gitkeep
// files. It does not classify roles itself: a .gitkeep is included only when
// ScanRoot already reported that the file has no declared role. Empty
// directories are a filesystem fact. Engine names and their interiors are
// omitted even when empty. Refuse is set when the board root is not a real
// directory; callers must not write in that case.
type ResidueList struct {
	Enabled  bool
	Files    []string
	Dirs     []string
	Warnings []Warning
	Refuse   string
}

// ResidueKept reports an engine or private directory residue must not enter
// or remove. Recognition grants no deletion authority.
func ResidueKept(rel string, policy boardpolicy.Policy) bool {
	if rel == "" || rel == "." {
		return true
	}
	base := filepath.Base(rel)
	if legacyEngineName(base) || boardstate.Classify(base) != boardstate.Unknown {
		return true
	}
	if boardstate.Classify(rel) != boardstate.Unknown {
		return true
	}
	return privateDir(rel, policy)
}

// Residue lists residue under tasksDir. A missing tasks directory is an empty
// result. A symlink board root sets Refuse and does not open the target.
func Residue(root, tasksDir string, policy boardpolicy.Policy) (residue ResidueList, err error) {
	residue.Enabled = policy.FileRolesEnabled()
	base := tasksDir
	if !filepath.IsAbs(base) {
		base = filepath.Join(root, base)
	}
	info, err := os.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return residue, nil
	}
	if err != nil {
		return ResidueList{}, fmt.Errorf("lstat tasks directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		residue.Refuse = "tasks directory is not a non-symlink directory"
		return residue, nil
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return ResidueList{}, fmt.Errorf("open tasks directory: %w", err)
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	opened, err := r.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return ResidueList{}, errors.New("tasks directory changed while opening")
	}
	return ResidueRoot(r, policy)
}

// ResidueRoot lists residue through a caller-owned board handle. It never
// follows a symlink and never removes anything.
func ResidueRoot(r *os.Root, policy boardpolicy.Policy) (ResidueList, error) {
	residue := ResidueList{Enabled: policy.FileRolesEnabled()}
	flagged := map[string]bool{}
	if residue.Enabled {
		scan, err := ScanRoot(r, policy)
		if err != nil {
			return ResidueList{}, err
		}
		for _, finding := range scan.Findings {
			switch finding.Detail {
			case findingUndeclaredFile, findingNonMarkdownCard:
				flagged[finding.Path] = true
			}
		}
	}
	var files []string
	var dirs []string
	_, err := walkResidue(r, "", policy, flagged, residue.Enabled, &files, &dirs, &residue.Warnings)
	if err != nil {
		return ResidueList{}, err
	}
	sort.Strings(files)
	sort.Slice(dirs, func(i, j int) bool {
		di := strings.Count(dirs[i], "/")
		dj := strings.Count(dirs[j], "/")
		if di != dj {
			return di > dj
		}
		return dirs[i] < dirs[j]
	})
	residue.Files = files
	residue.Dirs = dirs
	return residue, nil
}

// walkResidue returns whether rel itself becomes empty after the selected
// .gitkeep files and empty child directories are removed. The board root is
// never reported as empty.
func walkResidue(r *os.Root, rel string, policy boardpolicy.Policy, flagged map[string]bool, enabled bool, files, dirs *[]string, warnings *[]Warning) (bool, error) {
	entries, err := readResidueDir(r, rel)
	if err != nil {
		return false, err
	}
	blocking := 0
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
			return false, fmt.Errorf("read %s: invalid directory entry", displayRel(rel))
		}
		child := name
		if rel != "" {
			child = rel + "/" + name
		}
		info, err := entry.Info()
		if err != nil {
			return false, fmt.Errorf("lstat %s: %w", child, err)
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			*warnings = append(*warnings, Warning{Path: child, Cause: "symlink is not followed"})
			blocking++
			continue
		}
		if mode.IsDir() {
			if ResidueKept(child, policy) {
				blocking++
				continue
			}
			clears, err := walkResidue(r, child, policy, flagged, enabled, files, dirs, warnings)
			if err != nil {
				return false, err
			}
			if clears {
				*dirs = append(*dirs, child)
			} else {
				blocking++
			}
			continue
		}
		if enabled && name == ".gitkeep" && mode.IsRegular() && info.Size() == 0 && flagged[child] {
			*files = append(*files, child)
			continue
		}
		blocking++
	}
	return blocking == 0 && rel != "", nil
}

func readResidueDir(r *os.Root, rel string) ([]fs.DirEntry, error) {
	name := rel
	if name == "" {
		name = "."
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", displayRel(rel), err)
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", displayRel(rel), err)
	}
	return entries, nil
}

func displayRel(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}
