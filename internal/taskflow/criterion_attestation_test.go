package taskflow

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const junitPass = `<?xml version="1.0" encoding="utf-8"?><testsuites><testsuite tests="1" failures="0" errors="0" skipped="0"><testcase name="test_ok"/></testsuite></testsuites>`
const junitSkip = `<testsuites><testsuite tests="2" failures="0" errors="0" skipped="1"><testcase name="test_ok"/><testcase name="test_skip"><skipped/></testcase></testsuite></testsuites>`
const junitFail = `<testsuites><testsuite tests="1" failures="1" errors="0" skipped="0"><testcase name="test_fail"><failure/></testcase></testsuite></testsuites>`

func TestPytestCriterionStatus(t *testing.T) {
	for _, tc := range []struct {
		name, report, status string
		exitCode             *int
	}{
		{"pass", junitPass, "pass", code(0)},
		{"mixed pass and skip", junitSkip, "skipped", code(0)},
		{"failure", junitFail, "fail", code(1)},
		{"never started", "", "not-run", nil},
		{"interrupted", "", "not-run", code(2)},
		{"empty collection", "", "not-run", code(5)},
		{"warning limit", junitPass, "fail", code(6)},
		{"missing report", "", "", code(0)},
		{"success with failure", junitFail, "", code(0)},
		{"failure with success", junitPass, "", code(1)},
		{"erroneous counts", strings.Replace(junitSkip, `skipped="1"`, `skipped="0"`, 1), "", code(0)},
		{"unrecognized case outcome", strings.Replace(junitPass, `name="test_ok"/>`, `name="test_ok"><flakyFailure/></testcase>`, 1), "", code(0)},
		{"unexpected suite outcome", strings.Replace(junitPass, "</testsuite>", "<failure/></testsuite>", 1), "", code(0)},
		{"unexpected report content", strings.Replace(junitPass, "</testsuites>", "<wrapper><testsuite/></wrapper></testsuites>", 1), "", code(0)},
		{"duplicate suite count", strings.Replace(junitPass, `tests="1"`, `tests="0" tests="1"`, 1), "", code(0)},
		{"XML directive", "<!DOCTYPE testsuites>" + junitSkip, "", code(0)},
		{"trailing report", junitPass + junitFail, "", code(0)},
		{"unknown code", "", "", code(99)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := pytestObservation{ExitCode: tc.exitCode}
			if tc.report != "" {
				observed.JUnitSHA256 = reportDigest(tc.report)
			}
			got, err := pytestCriterionStatus(observed, []byte(tc.report))
			if got != tc.status || (err != nil) != (tc.status == "") {
				t.Fatalf("got %q, %v, want %q", got, err, tc.status)
			}
		})
	}
}

func TestAttestPytestCriterionRoundTrip(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	gitInitForTest(t, root)
	dir := filepath.Join(root, "tasks", "todo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	card := "---\nid: TASK-007\ntitle: Example\n---\n\n## Completion Criteria\n\n- [ ] one | verify: `true`\n"
	if err := os.WriteFile(filepath.Join(dir, "007-example.md"), []byte(card), 0644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "add", "tasks")
	gitAt(t, root, "commit", "-qm", "add card")
	commit := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	plan, err := PlanCriteria(ctx, root, "tasks", commit, "TASK-007", "")
	if err != nil || len(plan.Criteria) != 1 {
		t.Fatalf("plan = %#v, %v", plan, err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	target := CriterionEvidenceTarget{
		Repository: "example/project", Commit: commit, CardID: plan.CardID,
		Digest: plan.Criteria[0].Digest, Runner: "approved-ci", Platform: "darwin/arm64",
	}
	observed := pytestObservation{
		CriterionEvidenceTarget: target, Version: 1, Tree: plan.Tree, RunID: "42",
		ExitCode: code(0), JUnitSHA256: reportDigest(junitPass),
	}
	raw := fixtureJSON(t, observed)
	receipt, err := AttestPytestCriterion(ctx, root, "tasks", raw, []byte(junitPass), privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyCriterionEvidence(ctx, root, "tasks", target, receipt, publicPEM)
	if err != nil || !verified.Accepted || verified.RunID != "42" {
		t.Fatalf("verified = %#v, %v", verified, err)
	}
	if _, err := AttestPytestCriterion(ctx, root, "tasks", raw, []byte(junitSkip), privatePEM); err == nil {
		t.Fatal("signed a report with a different digest")
	}
	observed.Tree = strings.Repeat("0", len(plan.Tree))
	if _, err := AttestPytestCriterion(ctx, root, "tasks", fixtureJSON(t, observed), []byte(junitPass), privatePEM); err == nil {
		t.Fatal("signed an observation for a different tree")
	}
}

func code(value int) *int { return &value }

func reportDigest(report string) string {
	digest := sha256.Sum256([]byte(report))
	return hex.EncodeToString(digest[:])
}
