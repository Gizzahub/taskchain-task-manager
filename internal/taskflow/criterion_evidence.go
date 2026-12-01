package taskflow

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const criterionEvidenceType = "application/vnd.taskchain.criterion-result.v1+json"

// CriterionEvidenceTarget is supplied by the verifier's trusted configuration
// and requested operation, independently of the receipt.
type CriterionEvidenceTarget struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	CardID     string `json:"cardId"`
	Digest     string `json:"criterionDigest"`
	Runner     string `json:"runner"`
	Platform   string `json:"platform"`
}

type criterionResult struct {
	CriterionEvidenceTarget
	Version int    `json:"version"`
	Tree    string `json:"tree"`
	RunID   string `json:"runId"`
	Status  string `json:"status"`
}

// VerifiedCriterionEvidence records an authentic, matching result. Accepted
// is true only for a pass. Verification does not write to the board.
type VerifiedCriterionEvidence struct {
	criterionResult
	ReceiptSHA256 string `json:"receiptSha256"`
	Accepted      bool   `json:"accepted"`
}

// VerifyCriterionEvidence authenticates a single DSSE signature with a pinned
// Ed25519 key and resolves the requested criterion again from Git.
func VerifyCriterionEvidence(ctx context.Context, root, board string, target CriterionEvidenceTarget, receipt, publicKey []byte) (VerifiedCriterionEvidence, error) {
	if strings.TrimSpace(target.Repository) == "" || strings.TrimSpace(target.Runner) == "" ||
		!validCriterionPlatform(target.Platform) || !validCriterionDigest(target.Digest) {
		return VerifiedCriterionEvidence{}, fmt.Errorf("repository, runner, GOOS/GOARCH platform and criterion digest are required")
	}
	key, err := criterionPublicKey(publicKey)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	payload, err := authenticateCriterionReceipt(receipt, key)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	var result criterionResult
	if err := decodeCriterionJSON(payload, &result); err != nil {
		return VerifiedCriterionEvidence{}, fmt.Errorf("decode signed criterion result: %w", err)
	}
	if result.Version != 1 || strings.TrimSpace(result.RunID) == "" {
		return VerifiedCriterionEvidence{}, fmt.Errorf("criterion result requires version 1 and a run ID")
	}
	switch result.Status {
	case "pass", "fail", "not-run", "skipped":
	default:
		return VerifiedCriterionEvidence{}, fmt.Errorf("unknown criterion result status %q", result.Status)
	}
	plan, err := PlanCriteria(ctx, root, board, target.Commit, target.CardID, target.Digest)
	if err != nil {
		return VerifiedCriterionEvidence{}, err
	}
	target.CardID = plan.CardID
	if result.CriterionEvidenceTarget != target || result.Tree != plan.Tree {
		return VerifiedCriterionEvidence{}, fmt.Errorf("signed criterion result does not match the requested repository, commit, tree, card, digest, runner and platform")
	}
	digest := sha256.Sum256(receipt)
	return VerifiedCriterionEvidence{
		criterionResult: result,
		ReceiptSHA256:   hex.EncodeToString(digest[:]),
		Accepted:        result.Status == "pass",
	}, nil
}

func validCriterionPlatform(value string) bool {
	osName, arch, ok := strings.Cut(value, "/")
	if !ok || osName == "" || arch == "" {
		return false
	}
	for _, part := range []string{osName, arch} {
		for _, c := range part {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
				return false
			}
		}
	}
	return true
}

func criterionPublicKey(raw []byte) (ed25519.PublicKey, error) {
	block, rest := pem.Decode(bytes.TrimSpace(raw))
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 ||
		!bytes.HasPrefix(bytes.TrimSpace(raw), []byte("-----BEGIN PUBLIC KEY-----")) {
		return nil, fmt.Errorf("expected one PKIX PEM public key")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse criterion public key: %w", err)
	}
	publicKey, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("criterion public key must be Ed25519")
	}
	return publicKey, nil
}

func authenticateCriterionReceipt(raw []byte, key ed25519.PublicKey) ([]byte, error) {
	var payloadType, encodedPayload string
	var signatures []json.RawMessage
	if err := decodeDSSEObject(raw, map[string]any{
		"payloadType": &payloadType, "payload": &encodedPayload, "signatures": &signatures,
	}); err != nil {
		return nil, fmt.Errorf("decode criterion DSSE envelope: %w", err)
	}
	if payloadType != criterionEvidenceType || len(signatures) != 1 {
		return nil, fmt.Errorf("expected a criterion result envelope with one signature")
	}
	var encodedSignature string
	if err := decodeDSSEObject(signatures[0], map[string]any{"sig": &encodedSignature}); err != nil {
		return nil, fmt.Errorf("decode criterion DSSE signature: %w", err)
	}
	payload, err := decodeDSSEBase64(encodedPayload)
	if err != nil {
		return nil, fmt.Errorf("decode DSSE payload: %w", err)
	}
	signature, err := decodeDSSEBase64(encodedSignature)
	if err != nil {
		return nil, fmt.Errorf("decode DSSE signature: %w", err)
	}
	if !ed25519.Verify(key, criterionPAE(payload), signature) {
		return nil, fmt.Errorf("criterion result signature is invalid")
	}
	return payload, nil
}

func criterionPAE(payload []byte) []byte {
	prefix := fmt.Appendf(nil, "DSSEv1 %d %s %d ", len(criterionEvidenceType), criterionEvidenceType, len(payload))
	return append(prefix, payload...)
}

// Read only the recognized DSSE members. Extension values and keyid do not
// participate in signature verification and are skipped as opaque JSON.
func decodeDSSEObject(raw []byte, fields map[string]any) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("DSSE JSON must use UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return fmt.Errorf("expected a DSSE JSON object")
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		name := token.(string) // Inside an object, Token checks that the member name is a string.
		target, known := fields[name]
		if known {
			if target == nil {
				return fmt.Errorf("duplicate DSSE member %q", name)
			}
			fields[name] = nil
		} else {
			target = new(json.RawMessage)
		}
		if err := decoder.Decode(target); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after DSSE JSON object")
	}
	return nil
}

func decodeDSSEBase64(encoded string) ([]byte, error) {
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := encoding.Strict().DecodeString(encoded); err == nil {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("invalid base64")
}

func decodeCriterionJSON(raw []byte, target any) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("criterion evidence JSON must use UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := checkCriterionJSONValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after JSON value")
	}
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// Check for duplicates before typed decoding, including the case-insensitive
// matches that encoding/json allows for struct fields.
func checkCriterionJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 4 {
		return fmt.Errorf("criterion evidence JSON is nested too deeply")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		keys := make(map[string]bool)
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return fmt.Errorf("invalid JSON member name")
			}
			for _, c := range name {
				if c > 127 {
					return fmt.Errorf("criterion evidence JSON member names must be ASCII")
				}
			}
			name = strings.ToLower(name)
			if keys[name] {
				return fmt.Errorf("duplicate JSON member %q", name)
			}
			keys[name] = true
			if err := checkCriterionJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if err := checkCriterionJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = decoder.Token()
	return err
}
