package taskstore

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestClaimResumeFileRoleAdmissionAfterBoardDrift(t *testing.T) {
	t.Parallel()
	for _, version := range []int{4, 5} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			dir, move, _, _ := transitionFixture(t)
			bindWriterRoleFixture(t, dir, writerRolePolicy(t, version))
			if _, err := Transition(dir, move); err != nil {
				t.Fatal(err)
			}
			initial := ClaimRequest{ID: move.ID, Owner: move.Owner, Token: move.Token}
			if _, err := Release(dir, initial); err != nil {
				t.Fatal(err)
			}

			req := ClaimRequest{ID: move.ID, Owner: "resumer", Token: strings.Repeat("a", 32)}
			held, err := ClaimResume(dir, req)
			if err != nil || held.Status != "held" || held.ID != req.ID || held.Owner != req.Owner || held.Token != req.Token {
				t.Fatalf("initial resume = %+v, %v", held, err)
			}
			discoveryFile(t, dir, "unexpected.bin", "external\r\n")
			before := boardBytes(t, dir)
			if got, err := ClaimResume(dir, req); err != nil || got != held {
				t.Fatalf("held replay = %+v, %v", got, err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("held replay changed the board")
			}

			reject := func(attempt ClaimRequest, reason string) {
				t.Helper()
				snapshot := boardBytes(t, dir)
				if _, err := ClaimResume(dir, attempt); err == nil || !strings.Contains(err.Error(), reason) {
					t.Fatalf("expected %q, got %v", reason, err)
				}
				if !reflect.DeepEqual(snapshot, boardBytes(t, dir)) {
					t.Fatal("rejected resume changed the board")
				}
			}
			other := req
			other.Owner = "other"
			reject(other, "claim token already used")
			fresh := req
			fresh.Token = strings.Repeat("b", 32)
			reject(fresh, "already claimed")

			if _, err := Release(dir, req); err != nil {
				t.Fatal(err)
			}
			reject(req, "claim token already used")
			reject(fresh, "file-role admission")
		})
	}
}
