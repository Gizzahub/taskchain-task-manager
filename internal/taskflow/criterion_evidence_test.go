package taskflow

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type fixtureDSSEEnvelope struct {
	PayloadType string                 `json:"payloadType"`
	Payload     string                 `json:"payload"`
	Signatures  []fixtureDSSESignature `json:"signatures"`
}

type fixtureDSSESignature struct {
	KeyID string `json:"keyid,omitempty"`
	Sig   string `json:"sig"`
}

func TestVerifyCriterionEvidence(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	gitInitForTest(t, root)
	card := filepath.Join(root, "tasks", "todo", "007-example.md")
	if err := os.MkdirAll(filepath.Dir(card), 0755); err != nil {
		t.Fatal(err)
	}
	body := "---\nid: TASK-007\ntitle: Example\n---\n\n## Completion Criteria\n\n- [ ] one | verify: `true`\n"
	if err := os.WriteFile(card, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	gitAt(t, root, "add", "tasks")
	gitAt(t, root, "commit", "-qm", "add card")
	commit := strings.TrimSpace(gitAt(t, root, "rev-parse", "HEAD"))
	plan, err := PlanCriteria(ctx, root, "tasks", commit, "TASK-007", "")
	if err != nil || len(plan.Criteria) != 1 {
		t.Fatalf("plan = %#v, %v", plan, err)
	}
	pub, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	target := CriterionEvidenceTarget{
		Repository: "example/project", Commit: commit, CardID: plan.CardID,
		Digest: plan.Criteria[0].Digest, Runner: "example-ci", Platform: "linux/arm64",
	}
	result := criterionResult{
		CriterionEvidenceTarget: target, Version: 1, Tree: plan.Tree, RunID: "42", Status: "pass",
	}
	for _, status := range []string{"pass", "fail", "not-run", "skipped"} {
		t.Run(status, func(t *testing.T) {
			signed := result
			signed.Status = status
			receipt := signCriterionFixture(t, fixtureJSON(t, signed), privateKey)
			verified, err := VerifyCriterionEvidence(ctx, root, "tasks", target, receipt, key)
			if err != nil || verified.Status != status || verified.Accepted != (status == "pass") ||
				len(verified.ReceiptSHA256) != 64 {
				t.Fatalf("verified = %#v, %v", verified, err)
			}
		})
	}

	for field, mutate := range map[string]func(*criterionResult){
		"repository": func(r *criterionResult) { r.Repository = "another/project" },
		"commit":     func(r *criterionResult) { r.Commit = strings.Repeat("0", len(commit)) },
		"tree":       func(r *criterionResult) { r.Tree = strings.Repeat("0", len(plan.Tree)) },
		"card":       func(r *criterionResult) { r.CardID = "TASK-008" },
		"digest":     func(r *criterionResult) { r.Digest = strings.Repeat("0", 64) },
		"runner":     func(r *criterionResult) { r.Runner = "local" },
		"platform":   func(r *criterionResult) { r.Platform = "linux/amd64" },
		"status":     func(r *criterionResult) { r.Status = "success" },
		"run ID":     func(r *criterionResult) { r.RunID = "" },
	} {
		t.Run(field, func(t *testing.T) {
			signed := result
			mutate(&signed)
			receipt := signCriterionFixture(t, fixtureJSON(t, signed), privateKey)
			if verified, err := VerifyCriterionEvidence(ctx, root, "tasks", target, receipt, key); err == nil || verified.Accepted {
				t.Fatalf("unexpected verification = %#v, %v", verified, err)
			}
		})
	}

	t.Run("ignore envelope extension", func(t *testing.T) {
		raw := signCriterionFixture(t, fixtureJSON(t, result), privateKey)
		extension := `{"extension":` + strings.Repeat("[", 10) + `{"확장":0}` + strings.Repeat("]", 10) + ","
		receipt := append([]byte(extension), raw[1:]...)
		if verified, err := VerifyCriterionEvidence(ctx, root, "tasks", target, receipt, key); err != nil || !verified.Accepted {
			t.Fatalf("verified = %#v, %v", verified, err)
		}
	})

	t.Run("duplicate status", func(t *testing.T) {
		payload := bytes.Replace(fixtureJSON(t, result), []byte(`"status":"pass"`), []byte(`"status":"fail","status":"pass"`), 1)
		receipt := signCriterionFixture(t, payload, privateKey)
		if _, err := VerifyCriterionEvidence(ctx, root, "tasks", target, receipt, key); err == nil {
			t.Fatal("duplicate signed status accepted")
		}
	})
	t.Run("invalid signature", func(t *testing.T) {
		var envelope fixtureDSSEEnvelope
		raw := signCriterionFixture(t, fixtureJSON(t, result), privateKey)
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatal(err)
		}
		envelope.Signatures[0].Sig = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
		if _, err := VerifyCriterionEvidence(ctx, root, "tasks", target, fixtureJSON(t, envelope), key); err == nil {
			t.Fatal("invalid signature accepted")
		}
	})
}

func fixtureJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func signCriterionFixture(t *testing.T, payload []byte, key ed25519.PrivateKey) []byte {
	t.Helper()
	const payloadType = "application/vnd.taskchain.criterion-result.v1+json"
	prefix := strings.Join([]string{"DSSEv1", strconv.Itoa(len(payloadType)), payloadType, strconv.Itoa(len(payload)), ""}, " ")
	return fixtureJSON(t, fixtureDSSEEnvelope{
		PayloadType: payloadType, Payload: base64.URLEncoding.EncodeToString(payload),
		Signatures: []fixtureDSSESignature{{KeyID: "fixture", Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, append([]byte(prefix), payload...)))}},
	})
}
