package taskstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadActivePolicyUsesBoundAuthorityWithoutWrites(t *testing.T) {
	dir := claimBoard(t)
	state := bindAuthorityFixture(t, dir, policyAuthorityBinding{AuthorityID: strings.Repeat("a", 32), Scope: "local"})
	before := boardBytes(t, dir)
	policy, err := ReadActivePolicy(dir)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := policy.Canonical()
	if err != nil || string(canonical) != string(state.Canonical) {
		t.Fatalf("ReadActivePolicy returned an unbound policy: %q %v", canonical, err)
	}
	if after := boardBytes(t, dir); !reflect.DeepEqual(after, before) {
		t.Fatal("read-only policy lookup changed board bytes")
	}
}

func TestReadActivePolicyRejectsWriterLockAndBrokenBinding(t *testing.T) {
	dir := claimBoard(t)
	bindAuthorityFixture(t, dir, policyAuthorityBinding{AuthorityID: strings.Repeat("a", 32), Scope: "local"})

	r, err := openBoard(dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := lock(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadActivePolicy(dir); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("ReadActivePolicy lock error = %v", err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(dir, policyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadActivePolicy(dir); err == nil || !strings.Contains(err.Error(), "bound policy") {
		t.Fatalf("ReadActivePolicy accepted missing authority policy: %v", err)
	}
}

func TestReadActivePolicyRejectsPendingSharedAuthority(t *testing.T) {
	_, owner, _ := sharedFixture(t)
	if _, err := EnableShared(owner, false); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop after common policy pending")
	if _, err := activatePolicyWithStep(owner, defaultPolicyBytes(t), PolicyActivationOptions{AllWorktrees: true}, func(at string) error {
		if at == "after-common-policy-pending" {
			return stop
		}
		return nil
	}); !errors.Is(err, stop) {
		t.Fatalf("prepare pending shared authority: %v", err)
	}
	if _, err := ReadActivePolicy(owner); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("ReadActivePolicy accepted pending shared authority: %v", err)
	}
}

func TestTargetFileRoleAdmissionRejectsUnknownBeforePreparation(t *testing.T) {
	for _, version := range []int{4, 5} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			dir := claimBoard(t)
			discoveryFile(t, dir, "unexpected.bin", "preserve exactly\r\n")
			r, err := openBoard(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			unlock, err := lock(r)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()

			target := writerRolePolicy(t, version)
			binding := policyAuthorityBinding{AuthorityID: strings.Repeat("a", 32), Scope: "local"}
			before := boardBytes(t, dir)
			_, _, err = preparePolicyActivation(r, target, binding, "")
			if err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
				t.Fatalf("target admission error = %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("rejected target policy preparation changed the board")
			}
		})
	}
}
