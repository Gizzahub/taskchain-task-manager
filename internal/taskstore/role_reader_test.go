package taskstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/receiptpath"
)

func TestCurrentRoleReadsCompletedSelection(t *testing.T) {
	dir := rolePubFixture(t, false)
	for _, profile := range []receiptpath.Profile{
		{Base: "section-9", Amendment: "none"},
		{Base: "section-9", Amendment: "section-11"},
		{Base: "section-10", Amendment: "section-11"},
		{Base: "section-10", Amendment: "none"},
	} {
		t.Run(profile.Base+"/"+profile.Amendment, func(t *testing.T) {
			raw, _, admit := rolePubSelectedRequest(t, dir, 5, profile.Base, profile.Amendment)
			if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
				t.Fatal(err)
			}
			sharedGit(t, filepath.Dir(dir), "commit", "--allow-empty", "-m", "post-adoption HEAD")
			before := boardBytes(t, dir)
			calls := 0
			err := WithCurrentPolicy(dir, func(p boardpolicy.Policy, got receiptpath.Profile) error {
				calls++
				if !p.FileRolesEnabled() || got != profile {
					t.Fatalf("profile=%+v", got)
				}
				if _, err := List(dir); err == nil {
					t.Fatal("competing read took the owner lease")
				}
				return nil
			})
			if err != nil || calls != 1 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			entries, err := List(dir)
			if err != nil || len(entries) != 1 || entries[0].Card.ID != "TASK-1" {
				t.Fatalf("list: %+v %v", entries, err)
			}
			if _, err := Ready(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := Queue(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadActivePolicy(dir); err == nil {
				t.Fatal("detached policy returned")
			}
			if _, err := ListReadOnly(dir); err == nil {
				t.Fatal("unleased list succeeded")
			}
			if _, err := Create(dir, CreateRequest{Title: "blocked"}); err == nil {
				t.Fatal("ordinary writer accepted role owners")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("read or rejected write changed the board")
			}
		})
	}
}

func TestCurrentRoleRefusesPendingAndDamagedOwners(t *testing.T) {
	dir := rolePubFixture(t, false)
	raw, id, admit := rolePubRequest(t, dir, 4, "section-9")
	stop := errors.New("pause")
	_, err := rolePubApply(dir, raw, "", admit, func(at string) error {
		if at == "after-ids" {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatalf("interruption: %v", err)
	}
	refuse := func() {
		t.Helper()
		before := boardBytes(t, dir)
		if err := WithCurrentPolicy(dir, func(boardpolicy.Policy, receiptpath.Profile) error {
			t.Fatal("unverified policy reached consumer")
			return nil
		}); err == nil {
			t.Fatal("accepted invalid owners")
		}
		if _, err := List(dir); err == nil {
			t.Fatal("invalid projection")
		}
		if !reflect.DeepEqual(before, boardBytes(t, dir)) {
			t.Fatal("rejection changed the board")
		}
	}
	refuse()
	if _, err := rolePubApply(dir, nil, id, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Queue(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{policyActivationFile, transitionsFile, idsFile, policyFile} {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		refuse()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCurrentRoleRechecksIdentityAndNamespace(t *testing.T) {
	dir := rolePubFixture(t, false)
	raw, _, admit := rolePubRequest(t, dir, 4, "section-9")
	if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
		t.Fatal(err)
	}
	replaced := false
	err := WithCurrentPolicy(dir, func(boardpolicy.Policy, receiptpath.Profile) error {
		path := filepath.Join(dir, idsFile)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".next", data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".next", path); err != nil {
			t.Fatal(err)
		}
		replaced = true
		return nil
	})
	if !replaced || err == nil {
		t.Fatalf("same bytes replacement: %v", err)
	}
	loc, err := githistory.LocateBoard(context.Background(), dir)
	if err != nil || loc == nil {
		t.Fatalf("location: %v", err)
	}
	namespace := filepath.Join(loc.CommonDirectory, "taskchain-task-manager", "ids", loc.NamespaceKey)
	if err := os.Rename(namespace, namespace+".away"); err != nil {
		t.Fatal(err)
	}
	if _, err := List(dir); err == nil {
		t.Fatal("missing namespace accepted")
	}
	if _, err := os.Lstat(namespace); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reader initialized namespace: %v", err)
	}
}

func TestCurrentRoleReceiptProjections(t *testing.T) {
	for _, tc := range []struct {
		base, rel string
		valid     bool
	}{
		{"section-9", "receipts/TASK-1/review.md", true},
		{"section-10", "receipts/TASK-1/review.md", false},
		{"section-9", "todo/receipts/TASK-1/review.md", false},
		{"section-9", "receipts/invalid/review.md", false},
	} {
		t.Run(tc.base+"/"+tc.rel, func(t *testing.T) {
			dir := rolePubFixture(t, false)
			raw, _, admit := rolePubSelectedRequest(t, dir, 5, tc.base, "section-11")
			if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, filepath.FromSlash(tc.rel))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("not a task card"), 0600); err != nil {
				t.Fatal(err)
			}
			before := boardBytes(t, dir)
			entries, listErr := List(dir)
			_, readyErr := Ready(dir)
			_, queueErr := Queue(dir)
			if tc.valid {
				if len(entries) != 1 || entries[0].Card.ID != "TASK-1" || listErr != nil || readyErr != nil || queueErr != nil {
					t.Fatalf("allowed receipts: %v %v %v %v", entries, listErr, readyErr, queueErr)
				}
			} else if len(entries) != 0 || listErr == nil || readyErr == nil || queueErr == nil {
				t.Fatalf("invalid receipts: %v %v %v %v", entries, listErr, readyErr, queueErr)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("changed receipts or board")
			}
		})
	}
}
