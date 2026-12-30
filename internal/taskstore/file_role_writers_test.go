package taskstore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

// Synthetic authority setup exercises writers without enabling public activation.
func bindWriterRoleFixture(t *testing.T, dir string, p boardpolicy.Policy) {
	t.Helper()
	state := bindAuthorityFixture(t, dir, policyAuthorityBinding{AuthorityID: strings.Repeat("a", 32), Scope: "local"})
	r, err := openBoard(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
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
		for _, phase := range []string{"after-pending-journal", "after-card-0", "after-batch"} {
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
	for _, version := range []int{4, 5} {
		for _, op := range []string{"archive", "legacy-adoption"} {
			t.Run(string(rune('0'+version))+"/"+op, func(t *testing.T) {
				var dir string
				var raw []byte
				var req ArchiveRequest
				var legacy LegacyArchiveRequest
				if op == "archive" {
					dir, req, raw = archiveWriterFixture(t)
				} else {
					dir, legacy, raw = legacyArchiveWriterFixture(t)
					req = legacy.ArchiveRequest
				}
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				start := func(step func(string) error) (ArchiveResult, error) {
					if op == "archive" {
						return archiveWithStep(dir, req, true, false, step)
					}
					return legacyArchiveWithStep(dir, legacy, true, false, step)
				}
				const extra = "unexpected.bin"
				discoveryFile(t, dir, extra, "untracked\r\n")
				before := boardBytes(t, dir)
				if _, err := start(nil); err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), extra) {
					t.Fatalf("fresh request did not reject undeclared file: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("rejected archive changed the board or adopted storage")
				}
				if err := os.Remove(filepath.Join(dir, extra)); err != nil {
					t.Fatal(err)
				}
				if _, err := start(repairStopAt("after-archive-journal")); err == nil || !strings.Contains(err.Error(), "stop at after-archive-journal") {
					t.Fatalf("failed to reach pending archive: %v", err)
				}
				discoveryFile(t, dir, extra, "new file\r\n")
				pending := boardBytes(t, dir)
				var err error
				if op == "archive" {
					changed := req
					changed.Owner = "other"
					_, err = RecoverArchive(dir, changed)
				} else {
					changed := legacy
					changed.ApproveCompletion = true
					_, err = RecoverLegacyArchive(dir, changed)
				}
				if err == nil || !strings.Contains(err.Error(), "exact original request") || !reflect.DeepEqual(pending, boardBytes(t, dir)) {
					t.Fatalf("changed request did not preserve the pending archive: %v", err)
				}

				var result ArchiveResult
				if op == "archive" {
					result, err = RecoverArchive(dir, req)
				} else {
					result, err = RecoverLegacyArchive(dir, legacy)
				}
				if err != nil || result.Status != "completed" || result.RequestID != req.RequestID || result.CompletionEligible != (op == "archive") {
					t.Fatalf("recovery=%+v err=%v", result, err)
				}
				const target = "_archive/done/TASK-1.md"
				if got, err := os.ReadFile(filepath.Join(dir, target)); err != nil || result.Target != target || !bytes.Equal(got, raw) {
					t.Fatalf("archived card %s = %q, %v", result.Target, got, err)
				}
				completed := boardBytes(t, dir)
				if completed[extra] != pending[extra] {
					t.Fatal("recovery changed an unrelated file")
				}
				replay, err := start(nil)
				if err != nil || replay.RequestID != req.RequestID || replay.Status != result.Status || replay.CompletionEligible != result.CompletionEligible || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
					t.Fatalf("completed replay=%+v err=%v", replay, err)
				}
			})
		}
	}
}
