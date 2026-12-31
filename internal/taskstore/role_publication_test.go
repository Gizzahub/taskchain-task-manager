package taskstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

func rolePubFixture(t *testing.T, record bool) string {
	t.Helper()
	var dir string
	var req TransitionRequest
	if record {
		dir, req, _, _ = transitionFixture(t)
		if _, err := Release(dir, ClaimRequest{ID: req.ID, Owner: req.Owner, Token: req.Token}); err != nil {
			t.Fatal(err)
		}
	} else {
		dir = claimBoard(t)
	}
	active, err := ActivatePolicy(dir, defaultPolicyBytes(t), PolicyActivationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if record {
		req.Token = strings.Repeat("e", 32)
		claim := ClaimRequest{ID: req.ID, Owner: req.Owner, Token: req.Token}
		if _, err := Claim(dir, claim); err != nil {
			t.Fatal(err)
		}
		if _, err := Transition(dir, req); err != nil {
			t.Fatal(err)
		}
		if _, err := Release(dir, claim); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := RevisePolicy(dir, revisionPolicyBytes(t), PolicyRevisionOptions{ExpectedAuthorityID: active.AuthorityID, ExpectedDigest: active.Digest}); err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Dir(dir)
	sharedGit(t, repo, "init", "-b", "fixture")
	sharedGit(t, repo, "config", "commit.gpgsign", "false")
	sharedGit(t, repo, "add", "tasks")
	sharedGit(t, repo, "commit", "-m", "synthetic role source")
	return dir
}

func rolePubJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func rolePubRequest(t *testing.T, dir string, version int, profile string) ([]byte, string, rolePubAdmission) {
	t.Helper()
	return rolePubSelectedRequest(t, dir, version, profile, "none")
}

func rolePubSelectedRequest(t *testing.T, dir string, version int, profile, amendment string) ([]byte, string, rolePubAdmission) {
	t.Helper()
	return rolePubFixtureRequest(t, dir, version, profile, amendment, nil)
}

func rolePubFixtureRequest(t *testing.T, dir string, version int, profile, amendment string, fixture json.RawMessage) ([]byte, string, rolePubAdmission) {
	t.Helper()
	r, err := openBoard(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f, err := rolePubCapture(r)
	if err != nil {
		t.Fatal(err)
	}
	src, err := rolePubLoadSource(r, f)
	if err != nil {
		t.Fatal(err)
	}
	p := writerRolePolicy(t, version)
	canonical, err := p.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	sel := rp.Selector{BaseProfile: profile, Amendment: amendment}
	selection, err := sel.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	h, target, err := rolePubExtend(src.history, canonical, sel)
	if err != nil {
		t.Fatal(err)
	}
	j := rolePubJournal{Records: src.records, Digest: target.PolicyDigest, Authority: policyAuthorityBinding{AuthorityID: src.tuple.AuthorityID, Scope: "local"}}
	snapshot, err := policySnapshotWithLedger(r, p, rolePubProjection(j, h), nil, nil, &idLedger{SchemaVersion: 2, Reserved: src.reserved})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../roleprotocol/testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Support struct {
			Input json.RawMessage `json:"input"`
		} `json:"support"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if fixture != nil {
		vectors.Support.Input = fixture
	}
	support, err := rp.ParseSupport(vectors.Support.Input)
	if err != nil {
		t.Fatal(err)
	}
	supportDigest, err := support.Digest()
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Dir(dir)
	source := rolePubRevision(src.tuple)
	o := f.rolePubOriginal()
	original := map[string]any{"journal": o.Journal, "activation": o.Activation, "policy": o.Policy, "ids": o.IDs, "claims": rolePubClaims(o.Claims)}
	ack := map[string]any{"version": 1, "operator": "synthetic", "root": repo, "board": "tasks", "head": sharedGit(t, repo, "rev-parse", "HEAD"),
		"issuedAt": "2026-01-01T00:00:00Z", "expiresAt": "2026-01-01T01:00:00Z", "snapshot": snapshot, "original": original, "source": source,
		"participants": []string{repo}, "supportAccepted": true, "unsupportedStopped": true, "inflightDrained": true, "supportDigest": supportDigest,
		"target": map[string]any{"policyDigest": target.PolicyDigest, "selectionDigest": target.SelectionDigest, "bindingDigest": target.BindingDigest, "historyDigest": target.HistoryDigest}}
	transport := rolePubJSON(t, map[string]any{"version": 1, "original": original, "source": source, "policy": canonical, "selection": selection,
		"support": vectors.Support.Input, "ack": ack})
	parsed, err := rp.ParseTransport(transport)
	if err != nil {
		t.Fatal(err)
	}
	id, err := parsed.Ack.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return transport, id, func(digest, artifact string) (time.Time, error) {
		if digest != id || artifact != support.ArtifactSHA256 {
			return time.Time{}, errors.New("unexpected approval")
		}
		return parsed.Ack.IssuedAt, nil
	}
}

// An abrupt exit deliberately leaves both locks behind. Only the test parent,
// after reaping its own child, may remove those two synthetic lock directories.
func TestRolePublicationAbruptExit(t *testing.T) {
	phase := os.Getenv("TASKCHAIN_SYNTHETIC_ROLE_PHASE")
	if phase != "" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		transport, err := rp.ParseTransport(raw)
		if err != nil {
			t.Fatal(err)
		}
		abs, err := filepath.Abs("tasks")
		if err != nil || transport.Ack.BoardRoot() != abs {
			t.Fatal("unexpected fixture root")
		}
		admit := func(string, string) (time.Time, error) { return transport.Ack.IssuedAt, nil }
		_, err = rolePubApply(abs, raw, "", admit, func(at string) error {
			if at == phase {
				os.Exit(73)
			}
			return nil
		})
		t.Fatalf("missed interruption %s: %v", phase, err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"before-pending", "after-pending", "after-ids", "after-ids-published", "after-journal", "after-policy", "after-completed"} {
		t.Run(phase, func(t *testing.T) {
			dir := rolePubFixture(t, false)
			raw, id, admit := rolePubRequest(t, dir, 4, "section-9")
			before := boardBytes(t, dir)
			loc, err := githistory.LocateBoard(context.Background(), dir)
			if err != nil || loc == nil {
				t.Fatalf("location: %v", err)
			}
			cmd := exec.Command(exe, "-test.run=^TestRolePublicationAbruptExit$")
			cmd.Dir = filepath.Dir(dir)
			cmd.Env = append(os.Environ(), "TASKCHAIN_SYNTHETIC_ROLE_PHASE="+phase)
			cmd.Stdin = bytes.NewReader(raw)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("child: %s %v", output, err)
			}
			for _, root := range []string{dir, filepath.Join(loc.CommonDirectory, "taskchain-task-manager", "ids", loc.NamespaceKey)} {
				if err := os.Remove(filepath.Join(root, ".task-manager.lock")); err != nil {
					t.Fatal(err)
				}
			}
			if phase != "before-pending" {
				r, err := openBoard(dir)
				if err != nil {
					t.Fatal(err)
				}
				files, err := rolePubCapture(r)
				r.Close()
				if err != nil {
					t.Fatal(err)
				}
				s, role, err := rolePubReadState(files.activation)
				if err != nil {
					t.Fatal(err)
				}
				wantPhase := "pending"
				if phase == "after-ids-published" || phase == "after-journal" || phase == "after-policy" {
					wantPhase = "ids-published"
				}
				if phase == "after-completed" {
					wantPhase = "completed"
				}
				if s.Phase != wantPhase || role.AdoptionDigest != id || files.claims != nil ||
					bytes.Equal(files.ids, s.Plan.IDTarget) != (phase != "after-pending") ||
					bytes.Equal(files.journal, s.Plan.JournalTarget) != (phase == "after-journal" || phase == "after-policy" || phase == "after-completed") ||
					bytes.Equal(files.policy, s.Canonical) != (phase == "after-policy" || phase == "after-completed") {
					t.Fatalf("unexpected owner order at %s", phase)
				}
				if phase == "after-ids" {
					path := filepath.Join(dir, claimsFile)
					if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"records":[]}`), 0600); err != nil {
						t.Fatal(err)
					}
					conflict := boardBytes(t, dir)
					if _, err := rolePubApply(dir, nil, id, nil, nil); err == nil || !reflect.DeepEqual(conflict, boardBytes(t, dir)) {
						t.Fatal("absent claims CAS lost")
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
			}
			if phase == "before-pending" {
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("premature owner mutation")
				}
				if _, err := rolePubApply(dir, nil, id, nil, nil); err == nil {
					t.Fatal("recovered absent request")
				}
				if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := Create(dir, CreateRequest{Title: "blocked"}); err == nil {
					t.Fatal("ordinary writer admitted")
				}
				if err := os.WriteFile(filepath.Join(dir, "unrelated.bin"), []byte("later"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := rolePubApply(dir, nil, id, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			completed := boardBytes(t, dir)
			again, err := rolePubApply(dir, nil, id, nil, nil)
			if err != nil || got == "" || again != got || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
				t.Fatalf("not idempotent: %v", err)
			}
		})
	}
}

func TestRolePublicationConflictsAndRevision(t *testing.T) {
	dir := rolePubFixture(t, true)
	raw, id, admit := rolePubRequest(t, dir, 5, "section-9")
	before := boardBytes(t, dir)
	for _, refuse := range []rolePubAdmission{nil, func(string, string) (time.Time, error) { return time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), nil }} {
		if _, err := rolePubApply(dir, raw, "", refuse, nil); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) {
			t.Fatal("missing acceptance or expired request changed source")
		}
	}
	stop := errors.New("stop")
	if _, err := rolePubApply(dir, raw, "", admit, func(at string) error {
		if at == "after-pending" {
			return stop
		}
		return nil
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	pending := boardBytes(t, dir)
	if _, err := rolePubApply(dir, nil, strings.Repeat("a", 64), nil, nil); err == nil {
		t.Fatal("wrong identity")
	}
	if _, err := rolePubApply(dir, raw, "", admit, nil); err == nil || !reflect.DeepEqual(pending, boardBytes(t, dir)) {
		t.Fatal("fresh request replaced pending")
	}
	for _, name := range []string{idsFile, policyFile, transitionsFile, claimsFile, policyActivationFile} {
		path := filepath.Join(dir, name)
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		conflict := boardBytes(t, dir)
		if _, err := rolePubApply(dir, nil, id, nil, nil); err == nil || !reflect.DeepEqual(conflict, boardBytes(t, dir)) {
			t.Fatalf("overwrote %s", name)
		}
		if err := os.WriteFile(path, old, 0600); err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := os.ReadFile(filepath.Join(dir, policyActivationFile))
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := rolePubReadState(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, policyFile), s.Canonical, 0600); err != nil {
		t.Fatal(err)
	}
	first, err := rolePubApply(dir, nil, id, nil, nil)
	if err != nil || first != s.Authority {
		t.Fatalf("policy-first resume: %v", err)
	}
	idsPath := filepath.Join(dir, idsFile)
	data, err := os.ReadFile(idsPath)
	if err != nil {
		t.Fatal(err)
	}
	var ids rolePubIDs
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	ids.Reserved = append(ids.Reserved, "TASK-999999")
	if err := os.WriteFile(idsPath, rolePubJSON(t, ids), 0600); err != nil {
		t.Fatal(err)
	}
	current := boardBytes(t, dir)
	if _, err := rolePubApply(dir, nil, id, nil, nil); err != nil || !reflect.DeepEqual(current, boardBytes(t, dir)) {
		t.Fatalf("old image replay: %v", err)
	}
	if same, err := rolePubApply(dir, raw, "", nil, nil); err != nil || same != first || !reflect.DeepEqual(current, boardBytes(t, dir)) {
		t.Fatalf("completed request: %v", err)
	}
	next, _, approve := rolePubRequest(t, dir, 5, "section-10")
	second, err := rolePubApply(dir, next, "", approve, nil)
	if err != nil || first == second {
		t.Fatalf("selection revision: %v", err)
	}
	if _, err := rolePubApply(dir, nil, id, nil, nil); err == nil {
		t.Fatal("obsolete request accepted")
	}
}

func TestRolePublicationRechecksApproval(t *testing.T) {
	for _, change := range []string{"head", "card"} {
		t.Run(change, func(t *testing.T) {
			dir := rolePubFixture(t, false)
			raw, _, admit := rolePubRequest(t, dir, 4, "section-9")
			before := boardBytes(t, dir)
			called := false
			card := filepath.Join(dir, "todo", "TASK-1.md")
			var changed []byte
			_, err := rolePubApply(dir, raw, "", func(id, artifact string) (time.Time, error) {
				called = true
				if change == "head" {
					sharedGit(t, filepath.Dir(dir), "commit", "--allow-empty", "-m", "move HEAD")
				} else {
					old, err := os.ReadFile(card)
					if err != nil {
						t.Fatal(err)
					}
					changed = append(old, []byte("\nnew body\n")...)
					if err := os.WriteFile(card, changed, 0600); err != nil {
						t.Fatal(err)
					}
				}
				return admit(id, artifact)
			}, nil)
			if err == nil || !called {
				t.Fatalf("expected post-approval refusal: %v", err)
			}
			after := boardBytes(t, dir)
			if change == "card" {
				got, err := os.ReadFile(card)
				if err != nil || !bytes.Equal(got, changed) {
					t.Fatal("external card change was lost")
				}
				delete(before, "todo/TASK-1.md")
				delete(after, "todo/TASK-1.md")
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("stale approval published owners")
			}
		})
	}
}

func TestRolePublicationRetainsCompletedOwners(t *testing.T) {
	dir := rolePubFixture(t, true)
	if _, err := ReserveIDs(dir, []string{"TASK-77"}, false); err != nil {
		t.Fatal(err)
	}
	raw, id, admit := rolePubRequest(t, dir, 5, "section-9")
	if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
		t.Fatal(err)
	}
	next, _, approve := rolePubRequest(t, dir, 5, "section-10")
	for _, name := range []string{idsFile, transitionsFile} {
		path := filepath.Join(dir, name)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var edited []byte
		if name == idsFile {
			var ids rolePubIDs
			if err := json.Unmarshal(original, &ids); err != nil || len(ids.Reserved) == 0 {
				t.Fatal("fixture lacks reserved IDs")
			}
			ids.Reserved = ids.Reserved[:len(ids.Reserved)-1]
			edited = rolePubJSON(t, ids)
		} else {
			var journal rolePubJournal
			if err := json.Unmarshal(original, &journal); err != nil || len(journal.Records) == 0 {
				t.Fatal("fixture lacks completed records")
			}
			journal.Records = journal.Records[:0]
			edited = rolePubJSON(t, journal)
		}
		if err := os.WriteFile(path, edited, 0600); err != nil {
			t.Fatal(err)
		}
		before := boardBytes(t, dir)
		if _, err := rolePubApply(dir, nil, id, nil, nil); err == nil || !strings.Contains(err.Error(), "completed publication lost") {
			t.Fatalf("accepted loss in %s: %v", name, err)
		}
		if _, err := rolePubApply(dir, next, "", approve, nil); err == nil || !strings.Contains(err.Error(), "completed publication lost") {
			t.Fatalf("adopted loss in %s: %v", name, err)
		}
		if !reflect.DeepEqual(before, boardBytes(t, dir)) {
			t.Fatal("refusal modified owners")
		}
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
