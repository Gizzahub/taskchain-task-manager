package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const claimBranch = "refs/heads/task-manager/claims/demo"

func gitClaimClones(t *testing.T) (string, []string) {
	t.Helper()
	base := t.TempDir()
	for _, k := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_GLOBAL", "GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	remote := filepath.Join(base, "origin.git")
	gitOut(t, "init", "--bare", "-b", "main", "-q", remote)
	repos := []string{filepath.Join(base, "a"), filepath.Join(base, "b")}
	for i, repo := range repos {
		gitOut(t, "clone", "-q", remote, repo)
		if i == 1 {
			continue
		}
		gitOut(t, "-C", repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-qm", "seed")
		board := filepath.Join(repo, "tasks")
		for _, args := range [][]string{{"init", "--dir", board, "--json"}, {"create", "--dir", board, "--title", "synthetic", "--json"}} {
			var diag bytes.Buffer
			if code := run(args, &bytes.Buffer{}, &diag); code != 0 {
				t.Fatalf("fixture: %d %s", code, diag.String())
			}
		}
		if err := os.WriteFile(filepath.Join(board, ".task-manager-git-lease"), []byte("demo\n"), 0600); err != nil {
			t.Fatal(err)
		}
		gitOut(t, "-C", repo, "add", "tasks")
		gitOut(t, "-C", repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "synthetic board")
		gitOut(t, "-C", repo, "push", "origin", "HEAD:refs/heads/main")
	}
	return remote, repos
}

type leaseReply struct {
	code      int
	out, diag string
}

func leaseCall(repo, verb, id, token string, extra ...string) leaseReply {
	args := []string{verb, "--dir", filepath.Join(repo, "tasks"), "--id", id, "--owner", "shared-user", "--token", token, "--json"}
	var out, diag bytes.Buffer
	code := runClaim(append(args, extra...), &out, &diag)
	return leaseReply{code, out.String(), diag.String()}
}

func (r leaseReply) expect(t *testing.T, success bool) {
	t.Helper()
	if (r.code == 0) != success || (r.out != "") != success || (r.diag == "") != success {
		t.Fatalf("want success=%v: %+v", success, r)
	}
}

func TestGitClaimCompetingClones(t *testing.T) {
	remote, repos := gitClaimClones(t)
	tokens := []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}
	ids := []string{"TASK-1", "TASK-01"}
	replies := make([]leaseReply, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			replies[i] = leaseCall(repos[i], "claim", ids[i], tokens[i], "--git-lease", "demo")
		}()
	}
	close(start)
	wg.Wait()
	w := 0
	if replies[0].code != 0 {
		w = 1
	}
	other := 1 - w
	replies[w].expect(t, true)
	replies[other].expect(t, false)
	call := func(i int, verb string) leaseReply {
		return leaseCall(repos[i], verb, ids[i], tokens[i], "--git-lease", "demo")
	}
	tip := func() string { return gitOut(t, "-C", remote, "rev-parse", claimBranch) }
	held := tip()
	call(w, "claim").expect(t, true)
	call(other, "claim").expect(t, false)
	for _, verb := range []string{"claim", "release"} {
		leaseCall(repos[other], verb, ids[w], tokens[w], "--git-lease", "demo").expect(t, false)
	}
	if tip() != held {
		t.Fatal("replay or conflict changed the tip")
	}
	body := gitOut(t, "-C", remote, "log", "-1", "--format=%B", claimBranch)
	if strings.Contains(body, tokens[w]) || strings.Contains(body, "shared-user") {
		t.Fatal("raw request in Git")
	}
	call(w, "release").expect(t, true)
	call(other, "claim").expect(t, true)
	next := tip()
	call(w, "release").expect(t, true)
	call(w, "claim").expect(t, false)
	if tip() != next {
		t.Fatal("stale replay changed the new reservation")
	}
	call(other, "release").expect(t, true)
}

func TestGitClaimDisconnectAndMode(t *testing.T) {
	remote, repos := gitClaimClones(t)
	repo := repos[0]
	token := strings.Repeat("c", 32)
	call := func(verb string) leaseReply { return leaseCall(repo, verb, "TASK-1", token, "--git-lease", "demo") }
	leaseCall(repo, "claim", "TASK-1", token).expect(t, false)
	leaseCall(repo, "claim", "TASK-1", token, "--git-lease", "different").expect(t, false)
	call("claim").expect(t, true)
	if err := os.Rename(remote, remote+".offline"); err != nil {
		t.Fatal(err)
	}
	call("claim").expect(t, false)
	call("release").expect(t, false)
	if err := os.Rename(remote+".offline", remote); err != nil {
		t.Fatal(err)
	}
	leaseCall(repos[1], "claim", "TASK-1", strings.Repeat("f", 32), "--git-lease", "demo").expect(t, false)
	call("release").expect(t, true)
	leaseCall(repos[1], "claim", "TASK-1", strings.Repeat("f", 32), "--git-lease", "demo").expect(t, true)
}

func TestGitClaimMalformedLedger(t *testing.T) {
	remote, repos := gitClaimClones(t)
	repo := repos[0]
	gitOut(t, "-C", repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-qm", "bad ledger")
	gitOut(t, "-C", repo, "push", "origin", "HEAD:"+claimBranch)
	before := gitOut(t, "-C", remote, "rev-parse", claimBranch)
	leaseCall(repo, "claim", "TASK-1", strings.Repeat("d", 32), "--git-lease", "demo").expect(t, false)
	if gitOut(t, "-C", remote, "rev-parse", claimBranch) != before {
		t.Fatal("overwrote malformed state")
	}
}

func TestGitClaimResumeAndRecovery(t *testing.T) {
	remote, repos := gitClaimClones(t)
	token := strings.Repeat("e", 32)
	for _, repo := range repos {
		tasks := filepath.Join(repo, "tasks")
		if err := os.MkdirAll(filepath.Join(tasks, "doing"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(tasks, "todo", "TASK-1.md"), filepath.Join(tasks, "doing", "TASK-1.md")); err != nil {
			t.Fatal(err)
		}
	}
	resume := func(repo string) leaseReply {
		return leaseCall(repo, "claim", "TASK-1", token, "--git-lease", "demo", "--resume")
	}
	resume(repos[0]).expect(t, true)
	tip := gitOut(t, "-C", remote, "rev-parse", claimBranch)
	// Simulate interruption after the remote acknowledged but before local publication.
	local := filepath.Join(repos[0], "tasks", ".task-manager-claims.json")
	if err := os.Rename(local, filepath.Join(t.TempDir(), "previous")); err != nil {
		t.Fatal(err)
	}
	resume(repos[1]).expect(t, false)
	resume(repos[0]).expect(t, true)
	if gitOut(t, "-C", remote, "rev-parse", claimBranch) != tip {
		t.Fatal("recovery duplicated the remote write")
	}
	gitOut(t, "-C", repos[0], "add", "tasks/.task-manager-git-client")
	resume(repos[0]).expect(t, false)
}

func TestGitClaimOriginAndDeclaration(t *testing.T) {
	_, repos := gitClaimClones(t)
	repo := repos[0]
	call := func(token string) leaseReply { return leaseCall(repo, "claim", "TASK-1", token, "--git-lease", "demo") }
	token := strings.Repeat("d", 32)
	call(token).expect(t, true)
	other := filepath.Join(t.TempDir(), "other.git")
	gitOut(t, "init", "--bare", other)
	gitOut(t, "-C", repo, "remote", "set-url", "origin", other)
	call(token).expect(t, false)
	if out := gitOut(t, "-C", other, "for-each-ref"); out != "" {
		t.Fatal("used another remote")
	}
	marker := filepath.Join(repo, "tasks", ".task-manager-git-lease")
	if err := os.Rename(marker, marker+".bak"); err != nil {
		t.Fatal(err)
	}
	leaseCall(repo, "claim", "TASK-1", token).expect(t, false)
}

func TestGitClaimExplicitEmptyAndForeignRepository(t *testing.T) {
	remote, repos := gitClaimClones(t)
	outside := t.TempDir()
	board := filepath.Join(outside, "tasks")
	for _, args := range [][]string{{"init", "--dir", board, "--json"}, {"create", "--dir", board, "--title", "synthetic", "--json"}} {
		var diag bytes.Buffer
		if run(args, &bytes.Buffer{}, &diag) != 0 {
			t.Fatal(diag.String())
		}
	}
	token := strings.Repeat("c", 32)
	for _, verb := range []string{"claim", "release"} {
		got := leaseCall(outside, verb, "TASK-1", token, "--git-lease=")
		if got.code != 2 || got.out != "" {
			t.Fatalf("empty lease: %+v", got)
		}
	}
	if err := os.WriteFile(filepath.Join(board, ".task-manager-git-lease"), []byte("demo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("foreign git dir", func(t *testing.T) {
		t.Setenv("GIT_DIR", filepath.Join(repos[0], ".git"))
		t.Setenv("GIT_WORK_TREE", repos[0])
		leaseCall(outside, "claim", "TASK-1", token, "--git-lease", "demo").expect(t, false)
	})
	if _, err := os.Stat(filepath.Join(board, ".task-manager-git-client")); !os.IsNotExist(err) {
		t.Fatal("unexpected client enrollment", err)
	}
	if got := gitOut(t, "-C", remote, "for-each-ref", claimBranch); got != "" {
		t.Fatal("foreign origin changed")
	}
}
