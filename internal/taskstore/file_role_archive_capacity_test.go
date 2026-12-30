package taskstore

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestFileRoleArchiveCapacityAfterBoardDrift(t *testing.T) {
	t.Parallel()
	const foreign = "preserve exactly\r\n"
	id := strings.Repeat("a", 32)
	for _, version := range []int{4, 5} {
		for _, phase := range []string{"fresh", "after-capacity-payload", "after-capacity-local-pending", "after-capacity-local-protocol", "after-capacity-target", "after-capacity-completed"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, req, _ := archiveWriterFixture(t)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				archived, err := Archive(dir, req, true)
				if err != nil {
					t.Fatal(err)
				}
				root, err := os.OpenRoot(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				original, err := loadArchiveJournalForProtocol(root, 4)
				if err != nil || original.SchemaVersion != 1 || len(original.Records) != 1 {
					t.Fatalf("expected one schema 1 archive record: %v", err)
				}
				card, err := root.ReadFile(archived.Target)
				if err != nil {
					t.Fatal(err)
				}
				if phase != "fresh" {
					_, err := archiveCapacityWithStep(dir, id, true, false, repairStopAt(phase))
					if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
						t.Fatalf("did not reach %s: %v", phase, err)
					}
				}
				discoveryFile(t, dir, "unexpected.bin", foreign)
				before := boardBytes(t, dir)
				reject := func(upgrade string, resume bool, reason string) {
					t.Helper()
					_, err := ArchiveCapacity(dir, upgrade, !resume, resume)
					if err == nil || !strings.Contains(err.Error(), reason) {
						t.Fatalf("expected %q, got %v", reason, err)
					}
					if !reflect.DeepEqual(before, boardBytes(t, dir)) {
						t.Fatal("refused upgrade changed the board")
					}
				}

				// The payload alone is not authority to resume an upgrade.
				if phase == "fresh" || phase == "after-capacity-payload" {
					reject(id, true, "recovery journal not found")
					reject(id, false, "file-role admission")
					return
				}
				reject(strings.Repeat("b", 32), true, "belongs to another upgrade")
				reject(id, false, "adoption already recorded")
				result, err := ArchiveCapacity(dir, id, false, true)
				if err != nil || result.Status != "completed" || result.UpgradeID != id || result.StorageProtocol != 5 || result.JournalSchema != 2 {
					t.Fatalf("resume = %+v, %v", result, err)
				}
				tr, err := loadTransitionsForStorage(root)
				if err != nil || tr.StorageProtocol != 5 {
					t.Fatalf("persisted protocol = %d, %v", tr.StorageProtocol, err)
				}
				got, err := loadArchiveJournalForProtocol(root, tr.StorageProtocol)
				original.SchemaVersion = 2
				if err != nil || !reflect.DeepEqual(got, original) {
					t.Fatalf("upgrade did not preserve journal scope and records: %v", err)
				}
				if raw, err := root.ReadFile(archived.Target); err != nil || !bytes.Equal(raw, card) {
					t.Fatalf("archived card changed: %v", err)
				}
				if raw, err := root.ReadFile("unexpected.bin"); err != nil || string(raw) != foreign {
					t.Fatalf("foreign file = %q, %v", raw, err)
				}
				completed := boardBytes(t, dir)
				replay, err := ArchiveCapacity(dir, id, false, true)
				if err != nil || !reflect.DeepEqual(result, replay) || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
					t.Fatalf("repeated resume changed the result or board: %+v, %v", replay, err)
				}
			})
		}
	}
}
