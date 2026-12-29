package gitclaim

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var (
	boardPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")
	oidPattern   = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")
)

type repository struct {
	dir, ref string
}

// Keep both output size and process lifetime bounded, including when a
// Git helper inherits the stdout descriptor.
type response struct{ buf bytes.Buffer }

func (out *response) Write(p []byte) (int, error) {
	if len(p) > maxLedger+4096-out.buf.Len() {
		return 0, errors.New("oversized Git claim response")
	}
	return out.buf.Write(p)
}

// Run plumbing only. Never use the checkout index or move its HEAD. Do not
// expose transport diagnostics (which can contain URLs) to the caller.
func (r repository) git(ctx context.Context, input []byte, args ...string) (string, error) {
	// Never inherit an enclosing Git command's repository or index. Even
	// a plain directory outside a checkout must not use another origin.
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_NAMESPACE", "GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE", "GIT_EXEC_PATH"} {
		if os.Getenv(key) != "" {
			return "", fmt.Errorf("Git claims refuse repository override %s", key)
		}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_AUTHOR_NAME=Task Manager", "GIT_AUTHOR_EMAIL=claims@example.invalid",
		"GIT_COMMITTER_NAME=Task Manager", "GIT_COMMITTER_EMAIL=claims@example.invalid")
	cmd.Stdin = bytes.NewReader(input)
	cmd.WaitDelay = 2 * time.Second
	var out response
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s failed for remote claims: %w", args[0], err)
	}
	return strings.TrimSuffix(out.buf.String(), "\n"), nil
}

// OriginPin binds a local enrollment to one board and transport destination.
func OriginPin(dir, board string) (string, error) {
	if !boardPattern.MatchString(board) {
		return "", errors.New("invalid Git lease board name")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := repository{dir: dir}
	tracked, err := r.git(ctx, nil, "ls-files", "--cached", "--", ".task-manager-git-client", ".task-manager-claims.json")
	if err != nil {
		return "", err
	}
	if tracked != "" {
		return "", errors.New("Git claims require untracked client and local claim files")
	}
	fetch, err := r.git(ctx, nil, "remote", "get-url", "--all", "origin")
	if err != nil {
		return "", err
	}
	push, err := r.git(ctx, nil, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return "", err
	}
	if fetch == "" || strings.ContainsAny(fetch, "\r\n") || fetch != push {
		return "", errors.New("remote claims require one identical origin fetch and push URL")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(board+"\x00"+fetch))), nil
}

func (r repository) read(ctx context.Context, board string) (ledger, string, error) {
	line, err := r.git(ctx, nil, "ls-remote", "--refs", "origin", r.ref)
	if err != nil {
		return ledger{}, "", err
	}
	if line == "" {
		return ledger{Version: 1, Board: board, Claims: map[string]entry{}}, "", nil
	}
	oid, name, ok := strings.Cut(line, "\t")
	if !ok || !oidPattern.MatchString(oid) || name != r.ref {
		return ledger{}, "", errors.New("invalid claim ref response")
	}
	// Read only the observed commit. If it is no longer fetchable the
	// caller must retry, not guess which snapshot won.
	if _, err = r.git(ctx, nil, "fetch", "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--refmap=", "origin", oid); err != nil {
		return ledger{}, "", err
	}
	commit, err := r.git(ctx, nil, "cat-file", "commit", oid)
	if err != nil {
		return ledger{}, "", err
	}
	_, body, ok := strings.Cut(commit, "\n\n")
	if !ok {
		return ledger{}, "", errors.New("missing claim ledger")
	}
	l, err := decode([]byte(body), board)
	return l, oid, err
}

func (r repository) publish(ctx context.Context, l ledger, base string) error {
	data, err := json.Marshal(l)
	if err != nil || len(data) > maxLedger {
		return errors.New("remote claim ledger exceeds 1 MiB")
	}
	tree, err := r.git(ctx, nil, "mktree")
	if err != nil {
		return err
	}
	if !oidPattern.MatchString(tree) {
		return errors.New("invalid empty tree")
	}
	args := []string{"commit-tree", tree}
	if base != "" {
		args = append(args, "-p", base)
	}
	tip, err := r.git(ctx, append(data, '\n'), args...)
	if err != nil {
		return err
	}
	if !oidPattern.MatchString(tip) {
		return errors.New("invalid claim commit")
	}
	// Siblings cannot fast-forward each other. Never force, delete, or
	// automatically resend on refusal or missing acknowledgement.
	_, err = r.git(ctx, nil, "-c", "remote.origin.mirror=false", "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "origin", tip+":"+r.ref)
	if err != nil {
		return errors.New("remote claim update unconfirmed; retry the same operation, board, ID, owner and token")
	}
	return nil
}

// Apply re-reads origin on every invocation, including idempotent retries.
func Apply(dir, board, pin, id, owner, token string, action Action) error {
	if !boardPattern.MatchString(board) {
		return errors.New("invalid Git lease board name")
	}
	r := repository{dir: dir, ref: "refs/heads/task-manager/claims/" + board}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	current, err := OriginPin(dir, board)
	if err != nil {
		return err
	}
	if current != pin {
		return errors.New("origin changed during remote claim")
	}
	l, base, err := r.read(ctx, board)
	if err != nil {
		return err
	}
	changed, err := l.update(id, owner, token, action)
	if err != nil || !changed {
		return err
	}
	return r.publish(ctx, l, base)
}
