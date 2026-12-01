package taskflow

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// pytestObservation is produced by the trusted supervisor after the selected
// criterion runs. It binds the report bytes to the observed invocation.
type pytestObservation struct {
	CriterionEvidenceTarget
	Version     int    `json:"version"`
	Tree        string `json:"tree"`
	RunID       string `json:"runId"`
	ExitCode    *int   `json:"exitCode"`
	JUnitSHA256 string `json:"junitSha256"`
}

// AttestPytestCriterion emits DSSE evidence from a trusted observation. The
// caller must authenticate the supervisor and keep the key outside the worker.
func AttestPytestCriterion(ctx context.Context, root, board string, observation, junit, privatePEM []byte) ([]byte, error) {
	var observed pytestObservation
	if err := decodeCriterionJSON(observation, &observed); err != nil {
		return nil, fmt.Errorf("decode pytest observation: %w", err)
	}
	if observed.Version != 1 || strings.TrimSpace(observed.RunID) == "" ||
		strings.TrimSpace(observed.Repository) == "" || strings.TrimSpace(observed.Runner) == "" ||
		!validCriterionPlatform(observed.Platform) || !validCriterionDigest(observed.Digest) {
		return nil, fmt.Errorf("pytest observation requires version 1, run ID, repository, runner, platform and criterion digest")
	}
	plan, err := PlanCriteria(ctx, root, board, observed.Commit, observed.CardID, observed.Digest)
	if err != nil {
		return nil, err
	}
	if observed.Tree != plan.Tree || observed.CardID != plan.CardID {
		return nil, fmt.Errorf("pytest observation does not match the committed tree and canonical card")
	}
	status, err := pytestCriterionStatus(observed, junit)
	if err != nil {
		return nil, err
	}
	key, err := criterionPrivateKey(privatePEM)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(criterionResult{
		CriterionEvidenceTarget: observed.CriterionEvidenceTarget,
		Version:                 1,
		Tree:                    plan.Tree,
		RunID:                   observed.RunID,
		Status:                  status,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		PayloadType string              `json:"payloadType"`
		Payload     []byte              `json:"payload"`
		Signatures  []map[string][]byte `json:"signatures"`
	}{
		PayloadType: criterionEvidenceType,
		Payload:     payload,
		Signatures:  []map[string][]byte{{"sig": ed25519.Sign(key, criterionPAE(payload))}},
	})
}

func criterionPrivateKey(raw []byte) (ed25519.PrivateKey, error) {
	raw = bytes.TrimSpace(raw)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 ||
		!bytes.HasPrefix(raw, []byte("-----BEGIN PRIVATE KEY-----")) {
		return nil, fmt.Errorf("expected one PKCS #8 PEM private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse criterion private key: %w", err)
	}
	privateKey, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("criterion private key must be Ed25519")
	}
	return privateKey, nil
}

func pytestCriterionStatus(observed pytestObservation, junit []byte) (string, error) {
	if len(junit) != 0 || observed.JUnitSHA256 != "" {
		digest := sha256.Sum256(junit)
		if len(junit) == 0 || hex.EncodeToString(digest[:]) != observed.JUnitSHA256 {
			return "", fmt.Errorf("JUnit report does not match the supervisor's digest")
		}
	}
	if observed.ExitCode == nil {
		return "not-run", nil
	}
	switch *observed.ExitCode {
	case 0, 1:
		suite, err := readPytestJUnit(junit)
		if err != nil {
			return "", err
		}
		failures := *suite.Failures + *suite.Errors
		if *observed.ExitCode == 1 && failures > 0 {
			return "fail", nil
		}
		if *observed.ExitCode != 0 || failures != 0 || len(suite.Cases) == 0 {
			return "", fmt.Errorf("pytest exit code and JUnit outcomes do not establish a completed result")
		}
		if *suite.Skipped > 0 {
			return "skipped", nil
		}
		return "pass", nil
	case 2, 3, 4, 5:
		return "not-run", nil
	case 6:
		return "fail", nil
	default:
		return "", fmt.Errorf("unknown pytest exit code; record an interrupted invocation without an exit code")
	}
}

type pytestSuite struct {
	Tests    *int         `xml:"tests,attr"`
	Failures *int         `xml:"failures,attr"`
	Errors   *int         `xml:"errors,attr"`
	Skipped  *int         `xml:"skipped,attr"`
	Cases    []pytestCase `xml:"testcase"`
	Props    struct{}     `xml:"properties"`
	Unknown  []struct{}   `xml:",any"`
}

type pytestCase struct {
	Name    string     `xml:"name,attr"`
	Failure []struct{} `xml:"failure"`
	Error   []struct{} `xml:"error"`
	Skipped []struct{} `xml:"skipped"`
	Props   struct{}   `xml:"properties"`
	Stdout  struct{}   `xml:"system-out"`
	Stderr  struct{}   `xml:"system-err"`
	Unknown []struct{} `xml:",any"`
}

func readPytestJUnit(raw []byte) (pytestSuite, error) {
	var report struct {
		XMLName xml.Name      `xml:"testsuites"`
		Suites  []pytestSuite `xml:"testsuite"`
		Unknown []struct{}    `xml:",any"`
	}
	decoder := xml.NewTokenDecoder(pytestXMLTokens{xml.NewDecoder(bytes.NewReader(raw))})
	if err := decoder.Decode(&report); err != nil {
		return pytestSuite{}, fmt.Errorf("decode pytest JUnit report: %w", err)
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if space, ok := token.(xml.CharData); err != nil || !ok || len(bytes.TrimSpace(space)) != 0 {
			return pytestSuite{}, fmt.Errorf("unexpected trailing data in pytest JUnit report")
		}
	}
	if len(report.Unknown) != 0 || len(report.Suites) != 1 {
		return pytestSuite{}, fmt.Errorf("expected one pytest JUnit suite")
	}
	suite := report.Suites[0]
	if len(suite.Unknown) != 0 {
		return pytestSuite{}, fmt.Errorf("unsupported pytest JUnit suite content")
	}
	if suite.Tests == nil || suite.Failures == nil || suite.Errors == nil || suite.Skipped == nil ||
		*suite.Tests != len(suite.Cases) {
		return pytestSuite{}, fmt.Errorf("pytest JUnit suite counts are missing or inconsistent")
	}
	var failures, errors, skipped int
	for _, item := range suite.Cases {
		if item.Name == "" || len(item.Unknown) != 0 ||
			len(item.Failure)+len(item.Error)+len(item.Skipped) > 1 {
			return pytestSuite{}, fmt.Errorf("invalid pytest JUnit test case")
		}
		failures += len(item.Failure)
		errors += len(item.Error)
		skipped += len(item.Skipped)
	}
	if failures != *suite.Failures || errors != *suite.Errors || skipped != *suite.Skipped {
		return pytestSuite{}, fmt.Errorf("pytest JUnit suite counts disagree with the cases")
	}
	return suite, nil
}

type pytestXMLTokens struct{ source *xml.Decoder }

func (tokens pytestXMLTokens) Token() (xml.Token, error) {
	token, err := tokens.source.Token()
	if err != nil {
		return nil, err
	}
	switch element := token.(type) {
	case xml.Directive:
		return nil, fmt.Errorf("pytest JUnit report must not contain XML directives")
	case xml.StartElement:
		if element.Name.Space != "" {
			return nil, fmt.Errorf("pytest JUnit elements must not have a namespace")
		}
		seen := make(map[string]bool, len(element.Attr))
		for _, attr := range element.Attr {
			name := attr.Name.Local
			if attr.Name.Space != "" || name == "xmlns" || seen[name] {
				return nil, fmt.Errorf("invalid or duplicate pytest JUnit attribute %q", name)
			}
			seen[name] = true
		}
	}
	return token, nil
}
