package taskstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
)

// A synthetic completed cutover, never a production relocation procedure.
func installExternalFixture(t *testing.T, dir string) string {
	t.Helper()
	loc, err := githistory.LocateBoard(context.Background(), dir)
	if err != nil || loc == nil {
		t.Fatal("fixture Git location", err)
	}
	state := filepath.Join(loc.GitDirectory, "taskchain-task-manager", "boards", loc.NamespaceKey)
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{idsFile, transitionsFile, policyFile, claimsFile, policyActivationFile} {
		err := os.Rename(filepath.Join(dir, name), filepath.Join(state, name))
		if name == claimsFile && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func TestExternalRoleOwnerGuards(t *testing.T) {
	digest := testImage(t)
	for _, problem := range []string{"partial", "mixed", "symlink", "locked", "evidence", "legacy-lock"} {
		t.Run(problem, func(t *testing.T) {
			dir := writerFixture(t, digest, "section-10/none", "")
			state := installExternalFixture(t, dir)
			if _, err := List(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadActivePolicy(dir); err == nil {
				t.Fatal("detached policy")
			}
			if _, err := ListReadOnly(dir); err == nil {
				t.Fatal("detached list")
			}
			if err := Init(dir); err == nil {
				t.Fatal("legacy initialization")
			}
			if err := CheckUnboundWriter(dir); err == nil {
				t.Fatal("runtime entry")
			}
			var err error
			switch problem {
			case "partial":
				err = os.Remove(filepath.Join(state, idsFile))
			case "mixed":
				err = os.WriteFile(filepath.Join(dir, claimsFile), []byte("{}"), 0600)
			case "symlink":
				if err = os.Rename(state, state+".elsewhere"); err == nil {
					err = os.Symlink(state+".elsewhere", state)
				}
			case "locked":
				err = os.Mkdir(filepath.Join(state, ".task-manager.lock"), 0700)
			case "legacy-lock":
				err = os.Mkdir(filepath.Join(dir, ".task-manager.lock"), 0700)
			case "evidence":
				err = os.Mkdir(filepath.Join(dir, "todo", "evidence"), 0700)
			}
			if err != nil {
				t.Fatal(err)
			}
			before, owners := boardBytes(t, dir), boardBytes(t, state)
			if _, err := ReserveIDs(dir, []string{"TASK-72"}, false); err == nil {
				t.Fatal("damaged owner accepted")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(owners, boardBytes(t, state)) {
				t.Fatal("refusal mutated board or state")
			}
		})
	}
}

func TestExternalRoleRecoveryUnderOuterLease(t *testing.T) {
	dir := writerFixture(t, testImage(t), "section-10/section-11", "")
	state := installExternalFixture(t, dir)
	claim := ClaimRequest{ID: "TASK-1", Owner: "writer", Token: testToken}
	if _, err := Claim(dir, claim); err != nil {
		t.Fatal(err)
	}
	req := TransitionRequest{ID: claim.ID, Owner: claim.Owner, Token: claim.Token, RequestID: strings.Repeat("e", 32), From: "todo", To: "doing"}
	stopped := errors.New("stop")
	loc, err := githistory.LocateBoard(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := transitionWithStep(dir, req, func(at string) error {
		if at != "after-target" {
			return nil
		}
		for _, name := range []string{filepath.Join(loc.CommonDirectory, "ce", "task-runtime", "v1", "mutation.lock"), filepath.Join(loc.CommonDirectory, "taskchain-task-manager", "ids", loc.NamespaceKey, ".task-manager.lock"), filepath.Join(state, ".task-manager.lock")} {
			if _, err := os.Lstat(name); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, ".task-manager.lock")); !os.IsNotExist(err) {
			t.Fatal("lock in cards")
		}
		return stopped
	}); !errors.Is(err, stopped) {
		t.Fatalf("interrupt: %v", err)
	}
	if _, err := Recover(dir, req); err != nil {
		t.Fatal(err)
	}
	if _, err := Release(dir, claim); err != nil {
		t.Fatal(err)
	}
	if entries, err := List(dir); err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Path, "doing/") {
		t.Fatalf("replay: %+v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "todo")); !os.IsNotExist(err) {
		t.Fatal("empty source not pruned")
	}
}

func TestExternalRoleSharedReadmeAdmission(t *testing.T) {
	digest := testImage(t)
	for _, profile := range []string{"section-10/none", "section-10/section-11"} {
		t.Run(profile, func(t *testing.T) {
			dir := writerFixture(t, digest, profile, "")
			state := installExternalFixture(t, dir)
			if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Board\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Create(dir, CreateRequest{Title: "with readme"}); err != nil {
				t.Fatal(err)
			}
			if entries, err := List(dir); err != nil || len(entries) != 2 {
				t.Fatalf("list with README: %v %v", entries, err)
			}
			if _, err := Ready(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "todo", "README.md"), []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
			before, ownerBefore := boardBytes(t, dir), boardBytes(t, state)
			if _, err := List(dir); err == nil {
				t.Fatal("read accepted nested README")
			}
			if _, err := Ready(dir); err == nil {
				t.Fatal("ready accepted nested README")
			}
			if _, err := Create(dir, CreateRequest{Title: "blocked"}); err == nil {
				t.Fatal("write accepted nested README")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(ownerBefore, boardBytes(t, state)) {
				t.Fatal("rejection changed the board")
			}
		})
	}
}

func TestRoleWriterReceiptAdmission(t *testing.T) {
	digest := testImage(t)
	for _, profile := range []string{"section-9/none", "section-9/section-11", "section-10/none", "section-10/section-11"} {
		t.Run(profile, func(t *testing.T) {
			dir := writerFixture(t, digest, profile, "")
			state, base, anchor := dir, dir, "receipts/TASK-1/review.json"
			ref := anchor
			if strings.HasPrefix(profile, "section-10/") {
				state = installExternalFixture(t, dir)
				base = filepath.Dir(dir)
				anchor = "docs/task-reviews/TASK-1/review.json"
				ref = anchor
			} else if profile == "section-9/none" {
				ref = "tasks/" + anchor
			}
			file := filepath.Join(dir, "todo", "TASK-1.md")
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			set := func(value string) {
				t.Helper()
				next := strings.Replace(string(original), "---\n", "---\nquality-review-receipt: "+value+"\n", 1)
				if next == string(original) {
					t.Fatal("missing card header")
				}
				if err := os.WriteFile(file, []byte(next), 0600); err != nil {
					t.Fatal(err)
				}
			}
			claim := ClaimRequest{ID: "TASK-1", Owner: "writer", Token: testToken}
			reject := func() {
				t.Helper()
				before, owners := boardBytes(t, dir), boardBytes(t, state)
				if _, err := Claim(dir, claim); err == nil {
					t.Fatal("receipt accepted")
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(owners, boardBytes(t, state)) {
					t.Fatal("bad receipt changed board")
				}
			}
			for _, bad := range []string{strings.Replace(ref, "TASK-1", "TASK-2", 1), "legacy/review.json", "../" + ref, "null", ref} {
				set(bad)
				reject()
			}
			path := filepath.Join(base, anchor)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(file, path); err != nil {
				t.Fatal(err)
			}
			reject()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Claim(dir, claim); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			before, owners := boardBytes(t, dir), boardBytes(t, state)
			req := TransitionRequest{ID: claim.ID, Owner: claim.Owner, Token: claim.Token, RequestID: strings.Repeat("a", 32), From: "todo", To: "doing"}
			if _, err := Transition(dir, req); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(owners, boardBytes(t, state)) {
				t.Fatal("transition ignored missing receipt")
			}
			if _, err := Release(dir, claim); err != nil {
				t.Fatal(err)
			}
		})
	}
}
