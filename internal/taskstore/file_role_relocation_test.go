package taskstore

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func fileRoleRelocationFixture(t *testing.T, version int) (string, RelocationRequest) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(dir, CreateRequest{Title: "relocate"}); err != nil {
		t.Fatal(err)
	}
	// Both destinations are allowed, with no status rewrite. Only the
	// destination recorded in the journal may be used during recovery.
	d := boardpolicy.Declaration{
		Modules:     []string{},
		Relocations: []boardpolicy.Transition{{From: "todo", To: []string{"plan", "issue"}}},
	}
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
	bindWriterRoleFixture(t, dir, p)
	return dir, relocationRequestFor(t, dir)
}

func TestFileRoleRelocationAfterBoardDrift(t *testing.T) {
	t.Parallel()
	const foreign = "keep unchanged\r\n"
	for _, version := range []int{4, 5} {
		t.Run(fmt.Sprintf("v%d/fresh", version), func(t *testing.T) {
			dir, req := fileRoleRelocationFixture(t, version)
			discoveryFile(t, dir, "unexpected.bin", foreign)
			before := boardBytes(t, dir)
			if _, err := Relocate(dir, req, true); err == nil || !strings.Contains(err.Error(), "file-role admission") {
				t.Fatalf("new relocation did not reject undeclared file: %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("rejected relocation changed the board")
			}
		})

		for _, phase := range []string{"after-relocation-journal", "after-stage", "after-target", "after-source", "after-relocation-receipt"} {
			t.Run(fmt.Sprintf("v%d/%s", version, phase), func(t *testing.T) {
				dir, req := fileRoleRelocationFixture(t, version)
				_, err := relocateWithStep(dir, req, true, false, repairStopAt(phase))
				if err == nil || !strings.Contains(err.Error(), "stop at "+phase) {
					t.Fatalf("relocation did not reach %s: %v", phase, err)
				}
				discoveryFile(t, dir, "unexpected.bin", foreign)
				before := boardBytes(t, dir)
				altered := req
				altered.Target = "issue/TASK-1.md"
				if _, err := RecoverRelocation(dir, altered); err == nil || !strings.Contains(err.Error(), "another relocation") {
					t.Fatalf("same request ID with different target: %v", err)
				}
				if !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("changed destination mutated the board")
				}

				result, err := RecoverRelocation(dir, req)
				if err != nil || result.Status != "completed" || result.RequestID != req.RequestID || result.Target != req.Target {
					t.Fatalf("original relocation = %+v, %v", result, err)
				}
				for _, path := range []string{req.Source, altered.Target} {
					if _, err := os.Lstat(filepath.Join(dir, path)); !os.IsNotExist(err) {
						t.Fatalf("expected %s to be absent: %v", path, err)
					}
				}
				if got, err := os.ReadFile(filepath.Join(dir, req.Target)); err != nil || bytesDigest(got) != req.ExpectedSHA256 {
					t.Fatalf("destination did not preserve the original card: %v", err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, "unexpected.bin")); err != nil || string(got) != foreign {
					t.Fatalf("foreign file = %q, %v", got, err)
				}
				completed := boardBytes(t, dir)
				replay, err := Relocate(dir, req, false)
				if err != nil || !reflect.DeepEqual(replay, result) || !reflect.DeepEqual(completed, boardBytes(t, dir)) {
					t.Fatalf("completed replay changed the result or board: %+v, %v", replay, err)
				}
			})
		}
	}
}
