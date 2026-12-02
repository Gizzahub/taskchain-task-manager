package boardruntime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardfiles"
	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskflow"
)

// cleanupAdoption reports whether this worktree's board has opted into file
// roles. A missing board is unadopted. An unreadable board returns the error
// and the caller must not write: adoption is unknown, so the worktree lock
// must not be created either.
func cleanupAdoption(root string) (boardpolicy.Policy, bool, error) {
	policy, err := taskflow.ActiveBoardPolicy(root)
	if err != nil {
		return boardpolicy.Policy{}, false, err
	}
	return policy, policy.FileRolesEnabled(), nil
}

func applyCleanupGroupAdopted(ctx context.Context, root, source string, expected CleanupEntry, list func() ([]CleanupEntry, error), policy boardpolicy.Policy) error {
	lockDir, err := cleanupRuntimeDir(ctx, root)
	if err != nil {
		return err
	}
	lock := filepath.Join(lockDir, "apply.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		return fmt.Errorf("cleanup lock unavailable: %w", err)
	}
	defer func() { _ = os.Remove(lock) }()
	if err := sourceUnchanged(ctx, root, source, expected.SourceOID); err != nil {
		return err
	}
	current, err := list()
	if err != nil {
		return err
	}
	found := false
	for _, candidate := range current {
		if candidate.Path == expected.Path {
			found = reflect.DeepEqual(candidate, expected) && candidate.Removable
			break
		}
	}
	if !found {
		return fmt.Errorf("cleanup proof changed for %s; preview again", expected.Path)
	}
	paths := append(append([]string{}, expected.Artifacts...), expected.Path)
	identities := map[string]os.FileInfo{}
	for _, rel := range paths {
		if err := contained(root, rel, false); err != nil {
			return err
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		identities[rel] = info
	}
	var stagedFiles []stagedCleanup
	rollback := func(cause error) error {
		return rollbackStagedCleanup(ctx, root, expected.SourceOID, stagedFiles, cause)
	}
	for _, rel := range paths {
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
		if err := contained(root, rel, false); err != nil {
			return rollback(err)
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil || !os.SameFile(identities[rel], info) {
			return rollback(fmt.Errorf("cleanup file identity changed: %s", rel))
		}
		same, cmpErr := matchesSource(ctx, root, expected.SourceOID, rel)
		if cmpErr != nil || !same {
			return rollback(fmt.Errorf("cleanup file changed: %s", rel))
		}
		staged, err := stageCleanupFile(root, rel)
		if err != nil {
			return rollback(err)
		}
		stagedFiles = append(stagedFiles, stagedCleanup{path: rel, staged: staged})
		if err := verifyStagedCleanupFile(ctx, root, expected.SourceOID, rel, staged, identities[rel]); err != nil {
			return rollback(err)
		}
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(staged))); err != nil {
			return rollback(err)
		}
		stagedFiles[len(stagedFiles)-1].unlinked = true
	}
	if err := sourceUnchanged(ctx, root, source, expected.SourceOID); err != nil {
		return rollback(err)
	}
	tracked, err := trackedSet(ctx, root)
	if err != nil {
		return rollback(err)
	}
	refs, err := referenceFiles(ctx, root, tracked)
	if err != nil {
		return rollback(err)
	}
	tasksDir := taskflow.TasksDirName()
	for _, ref := range refs {
		if ref.path == expected.Path || containsPath(expected.Artifacts, ref.path) {
			continue
		}
		if ref.tracked && durableReviewReceipt(root, tasksDir, ref.path) {
			continue
		}
		if blocked, reason := namesEntry(tasksDir, ref, expected); blocked {
			return rollback(fmt.Errorf("cleanup reference added during apply: %s (%s)", ref.path, reason))
		}
	}
	if err := sourceUnchanged(ctx, root, source, expected.SourceOID); err != nil {
		return rollback(err)
	}
	if err := removeAdoptedCleanupDirs(root, tasksDir, expected, policy); err != nil {
		return err
	}
	return nil
}

type stagedCleanup struct {
	path     string
	staged   string
	unlinked bool
}

func cleanupRuntimeDir(ctx context.Context, root string) (string, error) {
	if err := gitEnv(); err != nil {
		return "", err
	}
	out, err := git(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", fmt.Errorf("cleanup runtime dir: resolve git dir: %w", err)
	}
	gitDir := strings.TrimSpace(string(out))
	if gitDir == "" || !filepath.IsAbs(gitDir) {
		return "", fmt.Errorf("cleanup runtime dir: git reported no absolute git dir")
	}
	runtime := filepath.Join(gitDir, "ce")
	if err := os.MkdirAll(runtime, 0o755); err != nil {
		return "", fmt.Errorf("cleanup runtime dir: %w", err)
	}
	dir := filepath.Join(runtime, "task-cleanup")
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("cleanup runtime dir: %w", err)
	}
	return dir, nil
}

func cleanupStageName(rel string) (string, error) {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("cleanup staging name: %w", err)
	}
	base := filepath.Base(rel)
	for strings.HasSuffix(base, ".md") {
		base = strings.TrimSuffix(base, ".md")
	}
	if base == "" || base == "." || base == ".." {
		return "", fmt.Errorf("cleanup staging name: %s", rel)
	}
	name := ".ce-task-cleanup-" + hex.EncodeToString(nonce[:]) + "-" + base
	if strings.HasSuffix(name, ".md") {
		return "", fmt.Errorf("cleanup staging name ends in .md")
	}
	return filepath.ToSlash(filepath.Join(filepath.Dir(rel), name)), nil
}

func stageCleanupFile(root, rel string) (string, error) {
	staged, err := cleanupStageName(rel)
	if err != nil {
		return "", err
	}
	parent := filepath.ToSlash(filepath.Dir(rel))
	if parent != "." {
		if err := contained(root, parent, true); err != nil {
			return "", err
		}
	}
	full := filepath.Join(root, filepath.FromSlash(staged))
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		return "", fmt.Errorf("cleanup staging name taken: %s", staged)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(rel)), full); err != nil {
		return "", fmt.Errorf("cleanup staging %s: %w", rel, err)
	}
	return staged, nil
}

func verifyStagedCleanupFile(ctx context.Context, root, sourceOID, rel, staged string, identity os.FileInfo) error {
	if err := contained(root, staged, false); err != nil {
		return err
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(staged)))
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(identity, info) {
		return fmt.Errorf("cleanup file identity changed while staged: %s", rel)
	}
	want, err := git(ctx, root, "show", sourceOID+":"+filepath.ToSlash(rel))
	if err != nil {
		return fmt.Errorf("cleanup source blob unreadable for %s: %w", rel, err)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(staged)))
	if err != nil || string(got) != string(want) {
		return fmt.Errorf("cleanup file changed while staged: %s", rel)
	}
	return nil
}

func rollbackStagedCleanup(ctx context.Context, root, sourceOID string, stagedFiles []stagedCleanup, cause error) error {
	var failures []string
	for i := len(stagedFiles) - 1; i >= 0; i-- {
		item := stagedFiles[i]
		if !item.unlinked {
			if err := unstageCleanupFile(root, item.path, item.staged); err != nil {
				failures = append(failures, err.Error())
			}
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(item.path))
		if _, err := os.Lstat(target); err == nil {
			failures = append(failures, item.path+": original path occupied")
			continue
		} else if !os.IsNotExist(err) {
			failures = append(failures, item.path+": "+err.Error())
			continue
		}
		parent := filepath.ToSlash(filepath.Dir(item.path))
		if parent != "." {
			if err := contained(root, parent, true); err != nil {
				failures = append(failures, err.Error())
				continue
			}
		}
		if err := restoreCleanupFile(context.WithoutCancel(ctx), root, sourceOID, item.path); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) == 0 {
		return cause
	}
	return fmt.Errorf("%w; rollback incomplete: %s", cause, strings.Join(failures, "; "))
}

func unstageCleanupFile(root, rel, staged string) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("%s kept as %s: original path occupied", rel, staged)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("%s kept as %s: %v", rel, staged, err)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(staged)), target); err != nil {
		return fmt.Errorf("%s kept as %s: %v", rel, staged, err)
	}
	return nil
}

func restoreCleanupFile(ctx context.Context, root, sourceOID, rel string) error {
	if _, err := git(ctx, root, "--literal-pathspecs", "restore", "--source="+sourceOID, "--worktree", "--", filepath.ToSlash(rel)); err != nil {
		return fmt.Errorf("%s: git restore: %w", rel, err)
	}
	return nil
}

func removeAdoptedCleanupDirs(root, tasksDir string, expected CleanupEntry, policy boardpolicy.Policy) error {
	for _, dir := range expected.ArtifactDirs {
		if err := removeEmptyCleanupDir(root, dir); err != nil {
			return err
		}
	}
	if err := removeEmptyBoardParents(root, tasksDir, expected.Path, policy); err != nil {
		return err
	}
	for _, artifact := range expected.Artifacts {
		if err := removeEmptyBoardParents(root, tasksDir, artifact, policy); err != nil {
			return err
		}
	}
	return nil
}

func removeEmptyCleanupDir(root, rel string) error {
	rel = filepath.ToSlash(rel)
	if filepath.IsAbs(rel) || rel == "." || filepath.Clean(rel) != rel {
		return fmt.Errorf("cleanup committed; directory cleanup: unsafe cleanup path: %s", rel)
	}
	current := root
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == ".." {
			return fmt.Errorf("cleanup committed; directory cleanup: unsafe cleanup path: %s", rel)
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("cleanup committed; directory cleanup %s: %w", rel, err)
		}
		// A symlink or non-directory stays. Following it would remove a
		// target outside this path, and it is not an IO failure.
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil
		}
	}
	if err := os.Remove(current); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
			return nil
		}
		return fmt.Errorf("cleanup committed; directory cleanup %s: %w", rel, err)
	}
	return nil
}

func removeEmptyBoardParents(root, tasksDir, rel string, policy boardpolicy.Policy) error {
	board := filepath.ToSlash(tasksDir)
	dir := path.Dir(filepath.ToSlash(rel))
	for dir != "" && dir != "." && dir != board && strings.HasPrefix(dir, board+"/") {
		kept := strings.TrimPrefix(dir, board+"/")
		if boardfiles.ResidueKept(kept, policy) {
			return nil
		}
		full := filepath.Join(root, filepath.FromSlash(dir))
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			dir = path.Dir(dir)
			continue
		}
		if err != nil {
			return fmt.Errorf("cleanup committed; directory cleanup %s: %w", dir, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil
		}
		if err := os.Remove(full); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				dir = path.Dir(dir)
				continue
			}
			if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
				return nil
			}
			return fmt.Errorf("cleanup committed; directory cleanup %s: %w", dir, err)
		}
		dir = path.Dir(dir)
	}
	return nil
}
