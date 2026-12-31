package taskstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	rp "github.com/Gizzahub/taskchain-task-manager/internal/roleprotocol"
)

// Synthetic inputs exercise the complete decoder. They never leave the
// temporary repository and do not certify the CLI or stand in for review.
func writerFixtureSupport(t *testing.T, digest, profile, refuse string) json.RawMessage {
	t.Helper()
	profiles := []string{profile}
	allow := map[string]bool{"store.claim": true, "store.release": true, "store.create": true, "store.reserve-ids": true, "store.transition": true, "store.recover": true, "policy.upgrade": true, "policy.revise": true}
	evidence := map[string][]byte{}
	commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	if os.Getenv("TASKCHAIN_ROLE_BINARY") != "" {
		commit, tree = os.Getenv("GITHUB_SHA"), os.Getenv("TASKCHAIN_ROLE_TREE")
	}
	store := func(doc map[string]any) string {
		doc["sourceCommit"] = commit
		doc["sourceTree"] = tree
		doc["artifactSHA256"] = digest
		doc["version"] = 1
		raw := rolePubJSON(t, doc)
		h := bytesDigest(raw)
		evidence[h] = raw
		return h
	}
	decision := func(entry string) string {
		if allow[entry] && entry != refuse {
			return "allow"
		}
		return "refuse"
	}
	const command = "synthetic fixture, not an acceptance report"
	report := func(entries []string) string {
		var results []map[string]any
		for _, p := range profiles {
			for _, entry := range entries {
				results = append(results, map[string]any{"entry": entry, "profile": p, "decision": decision(entry), "passed": true})
			}
		}
		return store(map[string]any{"command": command, "exitCode": 0, "entries": results})
	}
	all := rp.RouteEntries()
	var routes []map[string]any
	for _, entry := range all {
		routes = append(routes, map[string]any{"entry": entry, "decision": decision(entry), "evidenceSHA256": report([]string{entry})})
	}
	summary := report(all)
	review := store(map[string]any{"grade": "strong", "verdict": "PASS", "reportSHA256": summary})
	return rolePubJSON(t, map[string]any{"version": 1, "protocol": 1, "sourceCommit": commit, "sourceTree": tree, "artifactSHA256": digest, "profiles": profiles, "routes": routes, "acceptance": map[string]any{"command": command, "reportSHA256": summary, "reviewSHA256": review}, "evidence": evidence})
}

func writerFixture(t *testing.T, digest, profile, refuse string) string {
	t.Helper()
	dir := rolePubFixture(t, false)
	base, amendment, _ := strings.Cut(profile, "/")
	raw, _, admit := rolePubFixtureRequest(t, dir, 5, base, amendment, writerFixtureSupport(t, digest, profile, refuse))
	if _, err := rolePubApply(dir, raw, "", admit, nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testImage(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("no kernel image handle for this platform")
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytesDigest(raw)
}

func TestRoleWriterCLI(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires kernel executable handle")
	}
	exe := os.Getenv("TASKCHAIN_ROLE_BINARY")
	if exe == "" {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal("missing pinned candidate")
		}
		exe = filepath.Join(t.TempDir(), "writer")
		if raw, err := exec.Command("go", "build", "-mod=readonly", "-o", exe, "../../cmd/taskchain-task-manager").CombinedOutput(); err != nil {
			t.Fatalf("CLI build: %v %s", err, raw)
		}
	}
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	digest := bytesDigest(raw)
	if os.Getenv("TASKCHAIN_ROLE_BINARY") != "" && digest != os.Getenv("TASKCHAIN_ROLE_SHA256") {
		t.Fatal("wrong candidate binary")
	}
	t.Run("refused-aliases", func(t *testing.T) {
		dir := writerFixture(t, digest, "section-9/none", "store.reserve-ids")
		before := boardBytes(t, dir)
		for _, args := range [][]string{{"reserve-ids", "--id", "TASK-8"}, {"import-ids", "--repo", filepath.Dir(dir), "--board", "tasks"}} {
			cmd := exec.Command(exe, append(args, "--dir", dir, "--json")...)
			cmd.Dir = filepath.Dir(dir)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "refuses store.reserve-ids") || !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatalf("alias %s refusal: %s %v", args[0], out, err)
			}
		}
	})
	for _, profile := range []string{"section-9/none", "section-9/section-11", "section-10/none", "section-10/section-11"} {
		t.Run(profile, func(t *testing.T) {
			dir := writerFixture(t, digest, profile, "")
			state := dir
			if strings.HasPrefix(profile, "section-10/") {
				before := boardBytes(t, dir)
				if _, err := ReserveIDs(dir, []string{"TASK-7"}, false); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) {
					t.Fatal("in-board owner accepted")
				}
				state = installExternalFixture(t, dir)
			}
			if strings.HasSuffix(profile, "/section-11") {
				runtimeDir := filepath.Join(filepath.Dir(dir), ".git", "ce", "task-runtime", "v1")
				if err := os.MkdirAll(runtimeDir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(runtimeDir, "executions.json")
				if err := os.WriteFile(path, []byte(`[{"task":"active"}]`), 0600); err != nil {
					t.Fatal(err)
				}
				before, ownerBefore := boardBytes(t, dir), boardBytes(t, state)
				for _, args := range [][]string{
					{"import-ids", "--repo", filepath.Dir(dir), "--board", "tasks"},
					{"reserve-ids", "--id", "TASK-8"},
					{"create", "--title", "synthetic"},
					{"claim", "--id", "TASK-1", "--owner", "writer", "--token", testToken},
					{"transition", "--id", "TASK-1", "--owner", "writer", "--token", testToken, "--request-id", strings.Repeat("d", 32), "--from", "todo", "--to", "doing"},
				} {
					cmd := exec.Command(exe, append(args, "--dir", dir, "--json")...)
					cmd.Dir = filepath.Dir(dir)
					out, err := cmd.CombinedOutput()
					if err == nil || !strings.Contains(string(out), "active runtime execution") || !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(ownerBefore, boardBytes(t, state)) {
						t.Fatalf("%s runtime refusal: %v %s", args[0], err, out)
					}
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			run := func(input string, args ...string) {
				t.Helper()
				cmd := exec.Command(exe, append(args, "--dir", dir, "--json")...)
				cmd.Dir = filepath.Dir(dir)
				cmd.Stdin = strings.NewReader(input)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				out, err := cmd.Output()
				if err != nil || !json.Valid(out) {
					t.Fatalf("%s: %v %s %s", args[0], err, out, stderr.String())
				}
			}
			run("", "import-ids", "--repo", filepath.Dir(dir), "--board", "tasks")
			run("", "reserve-ids", "--id", "TASK-8")
			before := boardBytes(t, dir)
			run("", "reserve-ids", "--id", "TASK-8")
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("reservation replay changed bytes")
			}
			run("", "create", "--title", "synthetic")
			if _, err := os.Stat(filepath.Join(dir, "todo", "TASK-9.md")); err != nil {
				t.Fatal(err)
			}
			run("", "claim", "--id", "TASK-1", "--owner", "writer", "--token", testToken)
			id := strings.Repeat("d", 32)
			run("", "transition", "--id", "TASK-1", "--owner", "writer", "--token", testToken, "--request-id", id, "--from", "todo", "--to", "doing")
			before = boardBytes(t, dir)
			run(testToken+"\n", "recover", "--id", "TASK-1", "--owner", "writer", "--token-stdin", "--request-id", id, "--from", "todo", "--to", "doing")
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("replay changed bytes")
			}
			run("", "release", "--id", "TASK-1", "--owner", "writer", "--token", testToken)
			second := strings.Repeat("f", 32)
			run("", "claim", "--resume", "--id", "TASK-1", "--owner", "writer", "--token", second)
			run("", "release", "--id", "TASK-1", "--owner", "writer", "--token", second)
			if entries, err := List(dir); err != nil || len(entries) != 2 {
				t.Fatalf("reader: %v %v", entries, err)
			}
			ownerBefore := boardBytes(t, state)
			before = boardBytes(t, dir)
			if _, err := ReserveIDs(dir, []string{"TASK-33"}, false); err == nil || !strings.Contains(err.Error(), "artifact digest mismatch") {
				t.Fatalf("another executable: %v", err)
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) || !reflect.DeepEqual(ownerBefore, boardBytes(t, state)) {
				t.Fatal("wrong executable mutated owners")
			}
		})
	}
}

func TestRoleWriterRecovery(t *testing.T) {
	digest := testImage(t)
	for _, phase := range []string{"after-journal", "after-target", "after-source", "after-receipt"} {
		t.Run(phase, func(t *testing.T) {
			dir := writerFixture(t, digest, "section-9/none", "")
			claim := ClaimRequest{ID: "TASK-1", Owner: "owner", Token: testToken}
			if _, err := Claim(dir, claim); err != nil {
				t.Fatal(err)
			}
			req := TransitionRequest{ID: claim.ID, Owner: claim.Owner, Token: claim.Token, RequestID: strings.Repeat("d", 32), From: "todo", To: "doing"}
			stopped := errors.New("stopped")
			if _, err := transitionWithStep(dir, req, func(at string) error {
				if at == phase {
					return stopped
				}
				return nil
			}); !errors.Is(err, stopped) {
				t.Fatalf("interruption: %v", err)
			}
			if err := os.Mkdir(filepath.Join(dir, "unassigned"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "unknown.txt"), []byte("preserve"), 0600); err != nil {
				t.Fatal(err)
			}
			before := boardBytes(t, dir)
			wrong := req
			wrong.Owner = "other"
			if _, err := Recover(dir, wrong); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("different request recovered")
			}
			if _, err := Recover(dir, req); err != nil {
				t.Fatal(err)
			}
			if _, err := Release(dir, claim); err != nil {
				t.Fatal(err)
			}
			before = boardBytes(t, dir)
			if _, err := Transition(dir, req); err != nil {
				t.Fatal(err)
			}
			if _, err := Release(dir, claim); err != nil {
				t.Fatal(err)
			}
			if _, err := Create(dir, CreateRequest{Title: "blocked"}); err == nil {
				t.Fatal("fresh writer ignored file drift")
			}
			if !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatal("replay or rejected write mutated board")
			}
		})
	}
}

func TestRoleWriterRefusals(t *testing.T) {
	digest := testImage(t)
	claim := ClaimRequest{ID: "TASK-1", Owner: "owner", Token: testToken}
	req := TransitionRequest{ID: claim.ID, Owner: claim.Owner, Token: claim.Token, RequestID: strings.Repeat("f", 32), From: "todo", To: "doing"}
	for _, route := range []string{"store.create", "store.claim", "store.release", "store.transition", "store.recover", "store.reserve-ids"} {
		t.Run(route, func(t *testing.T) {
			dir := writerFixture(t, digest, "section-9/none", route)
			if route == "store.transition" || route == "store.recover" {
				if _, err := Claim(dir, claim); err != nil {
					t.Fatal(err)
				}
			}
			before := boardBytes(t, dir)
			var err error
			switch route {
			case "store.create":
				_, err = Create(dir, CreateRequest{Title: "blocked"})
			case "store.reserve-ids":
				_, err = ReserveIDs(dir, []string{"TASK-9"}, false)
			case "store.claim", "store.release":
				_, err = Claim(dir, claim)
			case "store.transition", "store.recover":
				_, err = Transition(dir, req)
			}
			if err == nil || !strings.Contains(err.Error(), "refuses "+route) || !reflect.DeepEqual(before, boardBytes(t, dir)) {
				t.Fatalf("route refusal: %v", err)
			}
		})
	}
}

func TestRoleWriterPartialCreate(t *testing.T) {
	dir := writerFixture(t, testImage(t), "section-9/none", "")
	if _, err := createWithStep(dir, CreateRequest{ID: "TASK-6", Title: "partial"}, func(at string) error { return errors.New(at) }); err == nil || !strings.Contains(err.Error(), "ID TASK-6 is reserved") {
		t.Fatalf("missing partial failure: %v", err)
	}
	before := boardBytes(t, dir)
	if _, err := Create(dir, CreateRequest{ID: "TASK-6", Title: "retry"}); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) {
		t.Fatal("reused a reserved ID")
	}
}

func TestRoleWriterRetainsOtherClaims(t *testing.T) {
	dir := writerFixture(t, testImage(t), "section-9/none", "")
	if _, err := Create(dir, CreateRequest{Title: "second", ID: "TASK-2"}); err != nil {
		t.Fatal(err)
	}
	a := ClaimRequest{ID: "TASK-1", Owner: "one", Token: testToken}
	b := ClaimRequest{ID: "TASK-2", Owner: "two", Token: strings.Repeat("c", 32)}
	for _, req := range []ClaimRequest{a, b} {
		if _, err := Claim(dir, req); err != nil {
			t.Fatal(err)
		}
	}
	before := boardBytes(t, dir)
	wrong := a
	wrong.Owner = "other"
	if _, err := Release(dir, wrong); err == nil || !reflect.DeepEqual(before, boardBytes(t, dir)) {
		t.Fatal("wrong owner released claim")
	}
	for _, req := range []ClaimRequest{b, a} {
		if _, err := Release(dir, req); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRoleWriterRefusesParkedManualBeforeScan(t *testing.T) {
	p, err := boardpolicy.NewV5(boardpolicy.Declaration{Modules: []string{}, Zones: []string{"manual"}}, []boardpolicy.FileRoleV5{})
	if err != nil {
		t.Fatal(err)
	}
	w := roleWriter{currentRole: currentRole{policy: p, selector: rp.Selector{BaseProfile: "section-9", Amendment: "none"}}}
	if err := w.checkStructure(); err == nil || !strings.Contains(err.Error(), "manual workflow") {
		t.Fatalf("parked manual escaped admission: %v", err)
	}
}
