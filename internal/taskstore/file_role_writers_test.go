package taskstore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/testgit"
)

// Synthetic authority setup exercises writers without enabling public activation.
func bindWriterRoleFixture(t *testing.T, dir string, p boardpolicy.Policy) {
	t.Helper()
	bindAuthorityFixture(t, dir, policyAuthorityBinding{AuthorityID: strings.Repeat("a", 32), Scope: "local"})
	setWriterRolePolicy(t, dir, p)
}

// Preserve the fixture's existing authority, including any shared namespace.
func setWriterRolePolicy(t *testing.T, dir string, p boardpolicy.Policy) {
	t.Helper()
	r, err := openBoard(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	state, err := loadPolicyActivation(r)
	if err != nil {
		t.Fatal(err)
	}
	j, err := loadTransitions(r)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := p.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	j.PolicyDigest = bytesDigest(canonical)
	raw, err := encodeTransitionJournal(j, p)
	if err != nil {
		t.Fatal(err)
	}
	state.Canonical, state.Digest = canonical, j.PolicyDigest
	state.Plan.TargetJournal = bytesDigest(raw)
	for name, content := range map[string][]byte{policyFile: canonical, transitionsFile: raw} {
		if err := r.WriteFile(name, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := savePolicyActivation(r, state, false); err != nil {
		t.Fatal(err)
	}
}

func writerRolePolicy(t *testing.T, version int) boardpolicy.Policy {
	t.Helper()
	d := boardpolicy.Declaration{Modules: []string{}}
	var p boardpolicy.Policy
	var err error
	if version == 5 {
		p, err = boardpolicy.NewV5(d, []boardpolicy.FileRoleV5{})
	} else {
		d.FileRolesDeclared = true
		p, err = boardpolicy.New(d)
	}
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileRoleWritersRejectBeforePublication(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		for _, name := range []string{"README.md", "INDEX.md", "unexpected.bin"} {
			t.Run(string(rune('0'+version))+"/"+name, func(t *testing.T) {
				dir, req, _, _ := transitionFixture(t)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				discoveryFile(t, dir, name, "preserve exactly\r\n")
				for operation, run := range map[string]func() error{
					"create":     func() error { _, err := Create(dir, CreateRequest{Title: "must not publish"}); return err },
					"transition": func() error { _, err := Transition(dir, req); return err },
				} {
					before := boardBytes(t, dir)
					err := run()
					if err == nil || !strings.Contains(err.Error(), "file-role admission") {
						t.Fatalf("%s did not reject file roles: %v", operation, err)
					}
					if !reflect.DeepEqual(before, boardBytes(t, dir)) {
						t.Fatalf("%s changed cards, IDs, claims, journals, or directory entries", operation)
					}
				}
			})
		}
	}
}

func TestFileRoleWritersAcceptUnprojectedBoard(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			dir, req, _, want := transitionFixture(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			created, err := Create(dir, CreateRequest{Title: "synthetic new card"})
			if err != nil || created.Card.ID != "TASK-2" {
				t.Fatalf("create = %+v, %v", created, err)
			}
			result, err := Transition(dir, req)
			if err != nil || result.Status != "completed" {
				t.Fatalf("transition = %+v, %v", result, err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, result.Path))
			if err != nil || !bytes.Equal(raw, want) {
				t.Fatalf("transition changed unrelated card bytes: %q, %v", raw, err)
			}
		})
	}
}

func TestFileRolePendingRecoveryDoesNotReadmitCurrentBoard(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			checkFileRolePendingRecovery(t, version)
		})
	}
}

func checkFileRolePendingRecovery(t *testing.T, version int) {
	t.Helper()
	for _, phase := range []string{"after-journal", "after-target", "after-source", "after-receipt"} {
		for _, recoverOnly := range []bool{false, true} {
			t.Run(phase+"/"+map[bool]string{false: "transition", true: "recover"}[recoverOnly], func(t *testing.T) {
				dir, req, _, want := transitionFixture(t)
				p := writerRolePolicy(t, version)
				bindWriterRoleFixture(t, dir, p)
				stop := errors.New("synthetic interruption")
				if _, err := transitionWithStep(dir, req, func(at string) error {
					if at == phase {
						return stop
					}
					return nil
				}); !errors.Is(err, stop) {
					t.Fatalf("interruption not reached: %v", err)
				}
				discoveryFile(t, dir, "README.md", "external unassigned file")
				r, err := openBoard(dir)
				if err != nil {
					t.Fatal(err)
				}
				err = admitBoardFiles(r, p)
				if closeErr := r.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
				if err == nil {
					t.Fatal("fresh admission unexpectedly accepts the board")
				}
				result, err := executeTransition(dir, req, recoverOnly, nil)
				if err != nil || result.Status != "completed" {
					t.Fatalf("original request did not recover: %+v, %v", result, err)
				}
				raw, err := os.ReadFile(filepath.Join(dir, result.Path))
				if err != nil || !bytes.Equal(raw, want) {
					t.Fatalf("recovery changed unrelated bytes: %q, %v", raw, err)
				}
				external, err := os.ReadFile(filepath.Join(dir, "README.md"))
				if err != nil || string(external) != "external unassigned file" {
					t.Fatalf("recovery changed the unassigned file: %q, %v", external, err)
				}
				before := boardBytes(t, dir)
				if _, err := Transition(dir, req); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("completed replay changed board")
				}
			})
		}
	}
}

func TestFileRoleClaimReleaseAfterBoardDrift(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			dir := claimBoard(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			req := ClaimRequest{ID: "TASK-1", Owner: "worker", Token: testToken}
			held, err := Claim(dir, req)
			if err != nil || held.Status != "held" {
				t.Fatalf("initial claim = %+v, %v", held, err)
			}
			discoveryFile(t, dir, "unexpected.bin", "external\r\n")
			before := boardBytes(t, dir)
			if got, err := Claim(dir, req); err != nil || got != held {
				t.Fatalf("held replay = %+v, %v", got, err)
			}
			other := req
			other.Owner = "other"
			if _, err := Release(dir, other); err == nil {
				t.Fatal("released another owner's claim")
			}
			fresh := req
			fresh.Token = strings.Repeat("b", 32)
			if _, err := Release(dir, fresh); err == nil {
				t.Fatal("released a claim with a different token")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("replay or refused release changed the board")
			}

			released, err := Release(dir, req)
			if err != nil || released.Status != "released" {
				t.Fatalf("exact release = %+v, %v", released, err)
			}
			after := boardBytes(t, dir)
			before[claimsFile] = after[claimsFile]
			if !reflect.DeepEqual(before, after) {
				t.Fatal("release changed more than the claim ledger")
			}
			if got, err := Release(dir, req); err != nil || got != released {
				t.Fatalf("release replay = %+v, %v", got, err)
			}
			if _, err := Claim(dir, fresh); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
				t.Fatalf("fresh claim must recheck the board: %v", err)
			}
			if !reflect.DeepEqual(after, boardBytes(t, dir)) {
				t.Fatal("release replay or rejected reservation changed the board")
			}
		})
	}
}

func TestFileRoleContextReplayAfterBoardDrift(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			dir := claimBoard(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			if _, err := RegisterContext(dir, []byte(testContextIntent)); err != nil {
				t.Fatal(err)
			}
			discoveryFile(t, dir, "unexpected.bin", "external\r\n")
			before := boardBytes(t, dir)
			if got, err := RegisterContext(dir, []byte(testContextIntent)); err != nil || got.Status != "unchanged" {
				t.Fatalf("immutable context replay = %+v, %v", got, err)
			}
			next := strings.Replace(testContextIntent, `"revision":1`, `"revision":2`, 1)
			if _, err := RegisterContext(dir, []byte(next)); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
				t.Fatalf("new revision must recheck the board: %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("context replay or rejected revision changed the board")
			}
		})
	}
}

func TestFileRoleBundleResumeAfterBoardDrift(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		for _, phase := range []string{"after-pending-journal", "after-local-reservation", "after-card-0", "after-card-1", "after-batch"} {
			t.Run(string(rune('0'+version))+"/"+phase, func(t *testing.T) {
				dir := configuredFixture(t)
				raw := publicationRequest(t, dir)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				stop := errors.New("interrupt bundle publication")
				_, err := publishBundleWithStep(dir, raw, BundleOptions{Adopt: true}, func(at string) error {
					if at == phase {
						return stop
					}
					return nil
				})
				if !errors.Is(err, stop) {
					t.Fatalf("did not reach %s: %v", phase, err)
				}

				discoveryFile(t, dir, "unexpected.bin", "external\r\n")
				before := boardBytes(t, dir)
				if _, err := PublishBundle(dir, raw, BundleOptions{}); err == nil || !strings.Contains(err.Error(), "explicit resume") {
					t.Fatalf("implicit resume: %v", err)
				}
				changed := bytes.Replace(raw, []byte(`"First"`), []byte(`"Changed"`), 1)
				if bytes.Equal(raw, changed) {
					t.Fatal("request mutation did not apply")
				}
				if _, err := PublishBundle(dir, changed, BundleOptions{Resume: true}); err == nil || !strings.Contains(err.Error(), "different immutable content") {
					t.Fatalf("same ID with changed pending request: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("changed request mutated the pending board")
				}
				fresh, _ := bundleFixture(t)
				fresh.RequestID = strings.Repeat("b", 32)
				fresh.Batch.ID = "BATCH-" + strings.Repeat("b", 32)
				next, err := parsedBundle(t, fresh).Canonical()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := PublishBundle(dir, next, BundleOptions{Resume: true}); err == nil || !strings.Contains(err.Error(), "no recorded transaction") {
					t.Fatalf("unrelated resume: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("refused resume changed the pending board")
				}

				got, err := PublishBundle(dir, raw, BundleOptions{Resume: true})
				if err != nil || !got.Replayed || got.Status != "completed" || len(got.Tasks) != 2 || got.Tasks[0].ID != "TASK-1" || got.Tasks[1].ID != "TASK-2" {
					t.Fatalf("exact resume = %+v, %v", got, err)
				}
				after := boardBytes(t, dir)
				if after["unexpected.bin"] != before["unexpected.bin"] {
					t.Fatal("resume modified external file")
				}
				if replay, err := PublishBundle(dir, raw, BundleOptions{}); err != nil || !reflect.DeepEqual(replay, got) {
					t.Fatalf("completed replay = %+v, %v", replay, err)
				}
				if _, err := PublishBundle(dir, next, BundleOptions{}); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
					t.Fatalf("new bundle must recheck the board: %v", err)
				}
				if !reflect.DeepEqual(after, boardBytes(t, dir)) {
					t.Fatal("receipt replay or rejected publication changed the board")
				}
			})
		}
	}
}

func TestFileRoleArchiveAdmissionAndRecovery(t *testing.T) {
	t.Parallel()
	const foreign = "untracked\r\n"
	for _, version := range []int{4, 5} {
		t.Run(string(rune('0'+version))+"/fresh", func(t *testing.T) {
			dir, req, _ := archiveWriterFixture(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			discoveryFile(t, dir, "unexpected.bin", foreign)
			before := boardBytes(t, dir)
			if _, err := Archive(dir, req, true); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
				t.Fatalf("fresh archive did not reject undeclared file: %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("rejected archive changed the board or adopted storage")
			}
		})

		for _, phase := range []string{"after-archive-journal", "after-stage", "after-target", "after-source", "after-archive-receipt"} {
			t.Run(string(rune('0'+version))+"/"+phase, func(t *testing.T) {
				dir, req, raw := archiveWriterFixture(t)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				if _, err := archiveWithStep(dir, req, true, false, repairStopAt(phase)); err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
					t.Fatalf("failed to reach %s: %v", phase, err)
				}
				discoveryFile(t, dir, "unexpected.bin", foreign)
				before := boardBytes(t, dir)
				changed := req
				changed.Owner = "other"
				want := "pending archive requires its exact original request"
				if phase == "after-archive-receipt" {
					want = "request ID already used by another archive"
				}
				if _, err := RecoverArchive(dir, changed); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("owner change was not rejected on request identity: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("owner change mutated the board")
				}

				result, err := RecoverArchive(dir, req)
				const target = "_archive/done/TASK-1.md"
				if err != nil || result.Status != "completed" || result.RequestID != req.RequestID || result.Source != req.Source || result.Target != target || !result.CompletionEligible {
					t.Fatalf("recovery=%+v err=%v", result, err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, target)); err != nil || !bytes.Equal(got, raw) {
					t.Fatalf("archived card = %q, %v", got, err)
				}
				if _, err := os.Lstat(filepath.Join(dir, req.Source)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("archive source still present or inaccessible: %v", err)
				}
				completed := boardBytes(t, dir)
				if completed["unexpected.bin"] != before["unexpected.bin"] {
					t.Fatal("recovery changed an unrelated file")
				}
				replay, err := Archive(dir, req, false)
				if err != nil || replay.RequestID != req.RequestID || replay.Status != result.Status || !replay.CompletionEligible || replay.Target != target || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
					t.Fatalf("completed replay=%+v err=%v", replay, err)
				}
			})
		}
	}
}

// sharedPolicyFixture has already joined both worktrees to the same
// authority. Install matching synthetic file roles on both sides and in
// the common state without calling the public policy activation path.
func sharedWriterRoleFixture(t *testing.T, p boardpolicy.Policy) (string, string) {
	t.Helper()
	_, dir, peer := sharedPolicyFixture(t)
	s, release, err := acquireShared(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	setWriterRolePolicy(t, dir, p)
	setWriterRolePolicy(t, peer, p)
	canonical, err := p.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	state := *s.state
	authority := *state.Policy
	authority.Canonical, authority.Digest = canonical, bytesDigest(canonical)
	state.Policy = &authority
	if err := publishSharedState(s.root, state, false); err != nil {
		t.Fatal(err)
	}
	return dir, peer
}

func checkSharedWriterRoleRetry(t *testing.T, dir, peer, common string) {
	t.Helper()
	state := sharedRepairState(t, common)
	if state.Policy == nil || state.Policy.Phase != "active" || !slices.Contains(state.Reserved, identityKey("TASK-9")) {
		t.Fatal("shared policy or reservation missing after retry")
	}
	r, err := openBoard(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ledger, err := loadIDs(r)
	if err != nil || ledger.Namespace != state.NamespaceID || !slices.Contains(ledger.Reserved, identityKey("TASK-9")) {
		t.Fatalf("local ledger did not converge: %+v, %v", ledger, err)
	}
	for _, board := range []string{dir, peer} {
		p, err := ReadActivePolicy(board)
		if err != nil || !p.FileRolesEnabled() {
			t.Fatalf("shared policy binding lost: %v", err)
		}
	}
}

func TestFileRoleLedgerWriters(t *testing.T) {
	// The shared Git fixture uses process-wide environment isolation.
	testgit.IsolateConfig(t)
	for _, version := range []int{4, 5} {
		for _, operation := range []string{"reserve", "init"} {
			for _, scope := range []string{"local", "shared", "shared-policy"} {
				t.Run(fmt.Sprintf("v%d/%s/%s", version, operation, scope), func(t *testing.T) {
					var dir, peer, common string
					if scope != "local" {
						if scope == "shared-policy" {
							dir, peer = sharedWriterRoleFixture(t, writerRolePolicy(t, version))
						} else {
							_, dir, peer = sharedFixture(t)
							for _, board := range []string{dir, peer} {
								bindWriterRoleFixture(t, board, writerRolePolicy(t, version))
							}
							if _, err := EnableShared(dir, false); err != nil {
								t.Fatal(err)
							}
						}
						s, release, err := acquireShared(dir, true)
						if err != nil {
							t.Fatal(err)
						}
						common = filepath.Join(s.root.Name(), sharedStateFile)
						if err := release(); err != nil {
							t.Fatal(err)
						}
						if operation == "init" {
							// Make a refresh of the local ledger observable.
							if _, err := ReserveIDs(peer, []string{"TASK-9"}, false); err != nil {
								t.Fatal(err)
							}
						}
					} else {
						dir = filepath.Join(t.TempDir(), "tasks")
						if err := Init(dir); err != nil {
							t.Fatal(err)
						}
						bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
						if operation == "init" {
							if err := os.Remove(filepath.Join(dir, "todo")); err != nil {
								t.Fatal(err)
							}
						}
					}
					run := func() error {
						if operation == "init" {
							return Init(dir)
						}
						_, err := ReserveIDs(dir, []string{"TASK-9"}, false)
						return err
					}
					snapshot := func() []any {
						state := []any{boardBytes(t, dir)}
						if common != "" {
							raw, err := os.ReadFile(common)
							if err != nil {
								t.Fatal(err)
							}
							state = append(state, boardBytes(t, peer), raw)
						}
						return state
					}
					discoveryFile(t, dir, "unexpected.bin", "external\r\n")
					before := snapshot()
					if err := run(); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
						t.Errorf("expected refusal for unexpected.bin, got %v", err)
					}
					if !reflect.DeepEqual(before, snapshot()) {
						t.Fatal("refused operation changed board or shared state")
					}
					if err := os.Remove(filepath.Join(dir, "unexpected.bin")); err != nil {
						t.Fatal(err)
					}
					before = snapshot()
					if err := run(); err != nil {
						t.Fatal(err)
					}
					if reflect.DeepEqual(before, snapshot()) {
						t.Fatal("clean retry did not publish")
					}
					if scope == "shared-policy" {
						checkSharedWriterRoleRetry(t, dir, peer, common)
					}
				})
			}
		}
	}
}

func TestFileRoleEvidenceAdmissionAndReplay(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			dir := evidenceBoard(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			link := func(event, ref string) (EvidenceLinkResult, error) {
				raw := evidenceReceipt(event, "TASK-1")
				return LinkEvidence(dir, "TASK-1", raw, evidenceDigest(raw), ref)
			}
			for _, event := range []string{"event-1", "event-2"} {
				discoveryFile(t, dir, "unexpected.bin", "unassigned\r\n")
				before := boardBytes(t, dir)
				if event == "event-2" {
					if got, err := link("event-1", "original"); err != nil || got.Registered || got.EventID != "event-1" {
						t.Fatalf("immutable replay: %+v, %v", got, err)
					}
					if _, err := link("event-1", "changed"); err == nil || !strings.Contains(err.Error(), "different immutable link") {
						t.Fatalf("conflicting replay: %v", err)
					}
				}
				if _, err := link(event, "original"); err == nil || !strings.Contains(err.Error(), "file-role admission") ||
					!strings.Contains(err.Error(), "unexpected.bin") {
					t.Fatalf("new evidence %s must recheck the board: %v", event, err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("replay or refused evidence changed files or directories")
				}
				if err := os.Remove(filepath.Join(dir, "unexpected.bin")); err != nil {
					t.Fatal(err)
				}
				if got, err := link(event, "original"); err != nil || !got.Registered || got.EventID != event {
					t.Fatalf("clean retry %s: %+v, %v", event, got, err)
				}
			}
		})
	}
}

func TestFileRoleGuardedReviewRecovery(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		for _, phase := range []string{"fresh", "after-journal", "after-target", "after-source", "after-receipt"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, req, guard, raw := improveReviewFixture(t)
				policy := writerRolePolicy(t, version)
				bindWriterRoleFixture(t, dir, policy)
				digest, err := policy.Digest()
				if err != nil {
					t.Fatal(err)
				}
				guard.PolicyDigest = digest
				if phase != "fresh" {
					stop := errors.New("synthetic review interruption")
					_, err := executeTransitionWithGuard(dir, req, false, func(at string) error {
						if at == phase {
							return stop
						}
						return nil
					}, &guard)
					if !errors.Is(err, stop) {
						t.Fatalf("guarded publication did not reach %s: %v", phase, err)
					}
				}

				const stray = "external file\r\n"
				discoveryFile(t, dir, "unassigned.txt", stray)
				before := boardBytes(t, dir)
				reason := "Recover"
				if phase == "fresh" {
					reason = "file-role admission"
				}
				if _, err := TransitionToReview(dir, req, guard); err == nil || !strings.Contains(err.Error(), reason) {
					t.Fatalf("expected refusal with %q, got %v", reason, err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("guarded refusal changed the board")
				}
				if phase == "fresh" {
					return
				}

				result, err := Recover(dir, req)
				if err != nil || result.Status != "completed" || result.Path != guard.Target {
					t.Fatalf("recover original review: %+v, %v", result, err)
				}
				want := bytes.Replace(raw, []byte("[~] In Progress"), []byte("[>] Review"), 1)
				got, err := os.ReadFile(filepath.Join(dir, guard.Target))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("review target: %q, %v", got, err)
				}
				if _, err := os.Lstat(filepath.Join(dir, guard.Source)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("review source remains: %v", err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, "unassigned.txt")); err != nil || string(got) != stray {
					t.Fatalf("unassigned file: %q, %v", got, err)
				}
			})
		}
	}
}

func TestFileRoleSharedBundleRecovery(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		for _, phase := range []string{
			"after-empty-journal", "after-local-protocol", "after-common-protocol",
			"after-shared-reservation", "after-completed-receipt", "after-common-clear",
		} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, peer := sharedWriterRoleFixture(t, writerRolePolicy(t, version))
				raw := publicationRequest(t, dir)
				s, release, err := acquireShared(dir, false)
				if err != nil {
					t.Fatal(err)
				}
				common := filepath.Join(s.root.Name(), sharedStateFile)
				if err := release(); err != nil {
					t.Fatal(err)
				}
				peerBefore := boardBytes(t, peer)
				if _, err := publishBundleWithStep(dir, raw, BundleOptions{Adopt: true}, repairStopAt(phase)); err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
					t.Fatalf("did not reach %s: %v", phase, err)
				}
				discoveryFile(t, dir, "unexpected.bin", "external\r\n")
				before := boardBytes(t, dir)
				state := sharedRepairState(t, common)
				pending := phase == "after-shared-reservation"
				completed := phase == "after-completed-receipt" || phase == "after-common-clear"
				if (state.PendingBundle != nil) != (pending || phase == "after-completed-receipt") {
					t.Fatalf("unexpected shared pending marker: %+v", state.PendingBundle)
				}

				// A protocol marker alone does not authorize replay. Once the
				// request is recorded, only its immutable content may finish it.
				opts := BundleOptions{Adopt: !pending && !completed, Resume: pending}
				if opts.Adopt {
					if _, err := PublishBundle(dir, raw, BundleOptions{Resume: true}); err == nil || !strings.Contains(err.Error(), "no recorded transaction") {
						t.Fatalf("adoption mistaken for a recorded request: %v", err)
					}
					if _, err := PublishBundle(dir, raw, opts); err == nil || !strings.Contains(err.Error(), "file-role admission") {
						t.Fatalf("fresh request bypassed admission: %v", err)
					}
				} else {
					changed := bytes.Replace(raw, []byte(`"First"`), []byte(`"Changed"`), 1)
					if _, err := PublishBundle(dir, changed, opts); err == nil || !strings.Contains(err.Error(), "different immutable content") {
						t.Fatalf("changed request: %v", err)
					}
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(state, sharedRepairState(t, common)) {
					t.Fatal("refusal modified local or common state")
				}
				if opts.Adopt {
					if err := os.Remove(filepath.Join(dir, "unexpected.bin")); err != nil {
						t.Fatal(err)
					}
				}
				got, err := PublishBundle(dir, raw, opts)
				if err != nil || got.Status != "completed" || got.Replayed == opts.Adopt || len(got.Tasks) != 2 ||
					got.Tasks[0].ID != "TASK-2" || got.Tasks[1].ID != "TASK-3" {
					t.Fatalf("exact request: %+v, %v", got, err)
				}
				after := boardBytes(t, dir)
				if completed && !reflect.DeepEqual(before, after) {
					t.Fatal("receipt replay rewrote the local board")
				}
				if !opts.Adopt && after["unexpected.bin"] != before["unexpected.bin"] {
					t.Fatal("recovery modified external bytes")
				}
				if !reflect.DeepEqual(peerBefore, boardBytes(t, peer)) {
					t.Fatal("publication changed the peer board")
				}
				final := sharedRepairState(t, common)
				if final.PendingBundle != nil || !reflect.DeepEqual(state.Policy, final.Policy) ||
					!slices.Contains(final.Reserved, "TASK-2") || !slices.Contains(final.Reserved, "TASK-3") {
					t.Fatal("incomplete shared cleanup, policy change or missing reservation")
				}
			})
		}
	}
}
