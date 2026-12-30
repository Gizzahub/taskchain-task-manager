package taskstore

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
)

func improveReviewFixture(t *testing.T) (string, TransitionRequest, ReviewGuard, []byte) {
	t.Helper()
	dir, req, _, raw := transitionFixture(t)
	if _, err := Transition(dir, req); err != nil {
		t.Fatal(err)
	}
	req.From, req.To = "doing", "review"
	req.RequestID = strings.Repeat("2", 32)
	digest, err := boardpolicy.Default().Digest()
	if err != nil {
		t.Fatal(err)
	}
	guard := ReviewGuard{
		Source: "doing/custom-name.md", Target: "review/custom-name.md",
		SourceSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), PolicyDigest: digest,
	}
	return dir, req, guard, raw
}

func TestImproveReviewRejectsStaleGuard(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"source", "target", "bytes", "policy", "alias", "claim", "edge", "empty"} {
		t.Run(name, func(t *testing.T) {
			dir, req, guard, raw := improveReviewFixture(t)
			switch name {
			case "source":
				guard.Source = "doing/old-name.md"
			case "target":
				guard.Target = "review/old-name.md"
			case "bytes":
				if err := os.WriteFile(filepath.Join(dir, guard.Source), append(raw, '\n'), 0o640); err != nil {
					t.Fatal(err)
				}
			case "policy":
				guard.PolicyDigest = strings.Repeat("f", 64)
			case "alias":
				req.ID = "TASK-01"
			case "claim":
				req.Token = strings.Repeat("e", 32)
			case "edge":
				req.To, guard.Target = "blocked", "blocked/custom-name.md"
			case "empty":
				guard = ReviewGuard{}
			}
			before := boardBytes(t, dir)
			if _, err := TransitionToReview(dir, req, guard); err == nil {
				t.Fatal("guarded transition accepted invalid request")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("rejection modified the board")
			}
		})
	}
}

func TestImproveReviewSuccessAndReplay(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"pending", "completed"} {
		t.Run(state, func(t *testing.T) {
			dir, req, guard, raw := improveReviewFixture(t)
			if state == "pending" {
				stop := errors.New("synthetic interruption")
				_, err := transitionWithStep(dir, req, func(phase string) error {
					if phase == "after-journal" {
						return stop
					}
					return nil
				})
				if !errors.Is(err, stop) {
					t.Fatalf("expected pending transition, got %v", err)
				}
			} else {
				result, err := TransitionToReview(dir, req, guard)
				if err != nil || result.Path != guard.Target || result.Status != "completed" {
					t.Fatalf("review transition: %+v, %v", result, err)
				}
			}
			before := boardBytes(t, dir)
			if _, err := TransitionToReview(dir, req, guard); err == nil || !strings.Contains(err.Error(), "Recover") {
				t.Fatalf("expected explicit recovery instruction, got %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("guarded replay modified the board")
			}
			result, err := Recover(dir, req)
			if err != nil || result.Path != guard.Target || result.Status != "completed" {
				t.Fatalf("recovery: %+v, %v", result, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, guard.Target))
			want := bytes.Replace(raw, []byte("[~] In Progress"), []byte("[>] Review"), 1)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("review bytes: %q, %v", got, err)
			}
			if _, err := os.Lstat(filepath.Join(dir, guard.Source)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("source still exists: %v", err)
			}
		})
	}
}
