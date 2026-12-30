package taskstore

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFileRoleStatusRepairAfterBoardDrift(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(fmt.Sprintf("v%d/fresh", version), func(t *testing.T) {
			dir, req, _, _ := statusRepairFixture(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			discoveryFile(t, dir, "unexpected.bin", "preserve me\r\n")
			before := boardBytes(t, dir)
			if _, err := RepairStatus(dir, req, true); err == nil || !strings.Contains(err.Error(), "file-role admission") {
				t.Fatalf("fresh repair did not reject undeclared file: %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("rejected repair changed the board or adopted storage")
			}
		})

		for _, phase := range []string{"after-journal", "after-stage", "after-replacement", "after-receipt"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, req, _, want := statusRepairFixture(t)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				_, err := repairStatusWithStep(dir, req, true, false, repairStopAt(phase))
				if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
					t.Fatalf("repair did not reach %s: %v", phase, err)
				}

				const foreign = "preserve me\r\n"
				discoveryFile(t, dir, "unexpected.bin", foreign)
				before := boardBytes(t, dir)
				altered := req
				altered.ExpectedSHA256 = bytesDigest(want)
				if _, err := RecoverStatusRepair(dir, altered); err == nil || !strings.Contains(err.Error(), "different repair") {
					t.Fatalf("same ID with changed source digest: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("mismatched recovery changed the board")
				}

				result, err := RecoverStatusRepair(dir, req)
				if err != nil || result.Status != "completed" || result.RequestID != req.RequestID || !result.Changed {
					t.Fatalf("recover original repair = %+v, %v", result, err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, req.Path)); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("repaired card = %q, %v", got, err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, "unexpected.bin")); err != nil || string(got) != foreign {
					t.Fatalf("foreign file = %q, %v", got, err)
				}
				completed := boardBytes(t, dir)
				replay, err := RepairStatus(dir, req, false)
				if err != nil || replay != result || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
					t.Fatalf("completed replay changed the result or board: %+v, %v", replay, err)
				}
			})
		}
	}
}
