package taskstore

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFileRoleSharedActivationAfterPeerDrift(t *testing.T) {
	t.Parallel()
	const foreign = "keep peer bytes\r\n"
	for _, version := range []int{4, 5} {
		for _, phase := range []string{"fresh", "after-initializing", "after-local-0"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				_, a, b := sharedFixture(t)
				for _, dir := range []string{a, b} {
					bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				}
				s, release, err := acquireShared(a, true)
				if err != nil {
					t.Fatal(err)
				}
				common := filepath.Join(s.root.Name(), sharedStateFile)
				if err := release(); err != nil {
					t.Fatal(err)
				}

				if phase != "fresh" {
					_, err := enableSharedStep(a, false, repairStopAt(phase))
					if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
						t.Fatalf("did not reach %s: %v", phase, err)
					}
				}
				discoveryFile(t, b, "unexpected.bin", foreign)
				beforeA, beforeB := boardBytes(t, a), boardBytes(t, b)
				if phase == "fresh" {
					_, err := EnableShared(a, false)
					if err == nil || !strings.Contains(err.Error(), "file-role admission") || !strings.Contains(err.Error(), "unexpected.bin") {
						t.Fatalf("peer file did not block new activation: %v", err)
					}
					if _, err := os.Lstat(common); !os.IsNotExist(err) {
						t.Fatalf("expected no shared state after refusal: %v", err)
					}
					if !reflect.DeepEqual(beforeA, boardBytes(t, a)) || !reflect.DeepEqual(beforeB, boardBytes(t, b)) {
						t.Fatal("refused activation changed a local board")
					}
					return
				}

				pending := sharedRepairState(t, common)
				if pending.Phase != "initializing" || len(pending.Participants) != 2 {
					t.Fatalf("unexpected activation state: %s", pending.Phase)
				}
				if _, err := EnableShared(a, false); err == nil || !strings.Contains(err.Error(), "explicit --resume required") {
					t.Fatalf("implicit resume: %v", err)
				}
				if !reflect.DeepEqual(pending, sharedRepairState(t, common)) ||
					!reflect.DeepEqual(beforeA, boardBytes(t, a)) || !reflect.DeepEqual(beforeB, boardBytes(t, b)) {
					t.Fatal("implicit resume changed shared or local state")
				}

				result, err := EnableShared(a, true)
				if err != nil || result.Phase != "active" || result.NamespaceID != pending.NamespaceID || result.Worktrees != 2 {
					t.Fatalf("explicit resume = %+v, %v", result, err)
				}
				active := sharedRepairState(t, common)
				if active.Phase != "active" || active.NamespaceID != pending.NamespaceID || !reflect.DeepEqual(active.Reserved, pending.Reserved) {
					t.Fatal("resume did not preserve the recorded namespace and reservations")
				}
				for dir, before := range map[string]map[string]string{a: beforeA, b: beforeB} {
					root, err := os.OpenRoot(dir)
					if err != nil {
						t.Fatal(err)
					}
					defer root.Close()
					ledger, err := loadIDs(root)
					if err != nil || ledger.SchemaVersion != 3 || ledger.Namespace != pending.NamespaceID || !reflect.DeepEqual(ledger.Reserved, pending.Reserved) {
						t.Fatalf("local ledger = %+v, %v", ledger, err)
					}
					after := boardBytes(t, dir)
					delete(before, idsFile)
					delete(after, idsFile)
					if !reflect.DeepEqual(before, after) {
						t.Fatal("resume changed files outside the local ID ledger")
					}
				}
			})
		}
	}
}
