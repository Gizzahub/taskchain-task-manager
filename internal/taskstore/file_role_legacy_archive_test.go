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

func TestFileRoleLegacyArchiveAfterBoardDrift(t *testing.T) {
	t.Parallel()
	const foreign = "preserve exactly\r\n"
	for _, version := range []int{4, 5} {
		// On a standalone board the common-pending step has not recorded
		// the request locally. Retrying it still requires fresh admission.
		for _, phase := range []string{"fresh", "after-archive-common-pending"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, req, _ := legacyArchiveWriterFixture(t)
				bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
				if phase != "fresh" {
					_, err := legacyArchiveWithStep(dir, req, true, false, repairStopAt(phase))
					if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
						t.Fatalf("did not reach %s: %v", phase, err)
					}
				}
				discoveryFile(t, dir, "unexpected.bin", foreign)
				before := boardBytes(t, dir)
				if _, err := RecoverLegacyArchive(dir, req); err == nil || !strings.Contains(err.Error(), "matching legacy archive not found") {
					t.Fatalf("recovery without a recorded request: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("recovery without a record changed the board")
				}
				if _, err := AdoptLegacyArchive(dir, req, true); err == nil || !strings.Contains(err.Error(), "file-role admission") {
					t.Fatalf("new adoption did not reject undeclared file: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("rejected adoption changed the board")
				}
			})
		}

		for _, phase := range []string{"after-archive-journal", "after-archive-receipt"} {
			for _, approved := range []bool{false, true} {
				t.Run(fmt.Sprintf("v%d/%s/approved=%t", version, phase, approved), func(t *testing.T) {
					dir, req, raw := legacyArchiveWriterFixture(t)
					bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
					req.ApproveCompletion = approved
					_, err := legacyArchiveWithStep(dir, req, true, false, repairStopAt(phase))
					if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
						t.Fatalf("did not reach %s: %v", phase, err)
					}
					discoveryFile(t, dir, "unexpected.bin", foreign)
					before := boardBytes(t, dir)
					altered := req
					altered.ApproveCompletion = !approved
					wantError := "pending legacy archive requires its exact original request"
					if phase == "after-archive-receipt" {
						wantError = "request ID already used by different legacy archive"
					}
					if _, err := RecoverLegacyArchive(dir, altered); err == nil || !strings.Contains(err.Error(), wantError) {
						t.Fatalf("changed approval must fail on request identity: %v", err)
					}
					if !reflect.DeepEqual(before, boardBytes(t, dir)) {
						t.Fatal("changed approval mutated the board")
					}

					result, err := RecoverLegacyArchive(dir, req)
					if err != nil || result.Status != "completed" || result.RequestID != req.RequestID ||
						result.Source != req.Source || result.Target != req.Source || result.CompletionEligible != approved {
						t.Fatalf("original adoption = %+v, %v", result, err)
					}
					if got, err := os.ReadFile(filepath.Join(dir, req.Source)); err != nil || !bytes.Equal(got, raw) {
						t.Fatalf("archived card changed: %v", err)
					}
					if got, err := os.ReadFile(filepath.Join(dir, "unexpected.bin")); err != nil || string(got) != foreign {
						t.Fatalf("foreign file = %q, %v", got, err)
					}
					completed := boardBytes(t, dir)
					replay, err := AdoptLegacyArchive(dir, req, false)
					if err != nil || !reflect.DeepEqual(result, replay) || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
						t.Fatalf("completed replay changed the result or board: %+v, %v", replay, err)
					}
				})
			}
		}
	}
}
