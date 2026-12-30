package taskflow

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/boardpolicy"
	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
	"github.com/Gizzahub/taskchain-task-manager/internal/taskstore"
)

// A plan contains observations, never executable instructions supplied by a card.
// Every actionable unit is independent and covers exactly one transition.
type ImprovementPlan struct {
	Schema   string            `json:"schema"`
	Tracker  string            `json:"tracker"`
	Writer   string            `json:"writer"`
	Coverage string            `json:"coverage"`
	Board    string            `json:"board,omitempty"`
	Next     string            `json:"next"`
	Items    []Improvement     `json:"items"`
	Batch    *BatchProposal    `json:"batch,omitempty"`
	Check    *BatchCheckReport `json:"check,omitempty"`
}
type Improvement struct {
	ID       string              `json:"id"`
	Path     string              `json:"path"`
	Before   Status              `json:"before"`
	Findings []InspectionFinding `json:"findings"`
	Decision string              `json:"decision"`
	Review   *ReviewChange       `json:"review,omitempty"`
}
type ReviewChange struct {
	Target       string `json:"target"`
	After        string `json:"after"`
	SourceSHA256 string `json:"sourceSHA256"`
	ResultSHA256 string `json:"resultSHA256"`
	PolicyDigest string `json:"policyDigest"`
	Digest       string `json:"digest"`
	guard        taskstore.ReviewGuard
}

const ProductWriter = "taskchain-task-manager"

func PlanImprovements(root, tracker, writer string) (ImprovementPlan, error) {
	p := ImprovementPlan{Schema: "task-improve/1", Tracker: tracker, Writer: writer, Items: []Improvement{}, Coverage: "not-scanned"}
	if tracker != "local" {
		r, err := InspectBoard(root, tracker, "discover")
		p.Next = r.Next
		return p, err
	}
	dir, err := ResolveTasksDir()
	if err != nil {
		return p, err
	}
	cards, err := ReadIntakeCards(root)
	if err != nil {
		return p, err
	}
	policy, err := ActiveBoardPolicy(root)
	if err != nil {
		return p, err
	}
	pd, err := policy.Digest()
	if err != nil {
		return p, err
	}
	board, err := filepath.Abs(filepath.Join(root, dir))
	if err != nil {
		return p, err
	}
	var reviewDocs map[*Card]*card.Document
	if writer == ProductWriter {
		reviewDocs = make(map[*Card]*card.Document)
	}
	r := inspectCards(Inspection{Mode: "diagnose"}, dir, cards, reviewDocs)
	p.Board, p.Coverage = r.Board, r.Coverage
	p.Next = "Review each recommendation with the declared writer. Confirm implementation evidence before selecting a transition."
	byPath := map[string][]InspectionFinding{}
	for _, f := range r.Findings {
		byPath[f.Path] = append(byPath[f.Path], f)
	}
	batch := &BatchProposal{
		Schema: BatchProposalSchema, Excluded: []BatchUnplaced{}, Unresolved: []BatchUnplaced{},
		Residual: []ResidualSource{}, NewCards: []ResidualNewCard{},
	}
	permission, recovery := "approved-review-with-held-claim", "recover-original-transition"
	for _, c := range cards {
		findings := byPath[c.RepoRel()]
		if len(findings) == 0 {
			continue
		}
		item := Improvement{ID: c.ID, Path: c.RepoRel(), Before: c.Status, Findings: findings, Decision: "owner-review"}
		if doc := reviewDocs[c]; doc != nil && len(findings) == 1 && findings[0].Code == "human-verification-only" {
			item.Review = reviewChange(c, doc, board, pd, policy)
		}
		if item.Review != nil {
			item.Decision = "confirm-implementation"
			batch.Cards = append(batch.Cards, BatchCard{ID: c.ID, BatchBoundary: BatchBoundary{Repository: ".", Target: r.Board, Permission: &permission, Recovery: &recovery}})
			batch.Units = append(batch.Units, BatchUnit{Evidence: []BatchEvidence{}, Label: "review-" + c.ID, Cards: []string{c.ID}, Acceptance: "Only move to review; keep open criteria and evidence intact."})
		}
		p.Items = append(p.Items, item)
	}
	if len(batch.Cards) > 0 {
		p.Batch = batch
		p.Check = checkBatchCards(cards, batch)
		if !p.Check.Valid {
			for i := range p.Items {
				if p.Items[i].Review != nil {
					p.Items[i].Review = nil
					p.Items[i].Decision = "resolve-batch-conflict"
				}
			}
		}
	}
	return p, nil
}

func reviewChange(c *Card, doc *card.Document, board, pd string, policy boardpolicy.Policy) *ReviewChange {
	id, err := cardid.Parse(c.ID)
	if err != nil || id.Prefix != "TASK" || c.Status != StatusInProgress || !policy.Allows("doing", "review") || len(c.BlockedBy) > 0 {
		return nil
	}
	// Do not schedule a dependency chain as though a review completed a prerequisite.
	if len(c.DependsOn) > 0 || len(doc.View().DependsOn) > 0 {
		return nil
	}
	parts := strings.Split(c.TasksRel, "/")
	zone := 0
	if policy.IsModule(parts[0]) {
		zone = 1
	} else if len(parts) != 2 {
		return nil
	}
	if len(parts) <= zone+1 || parts[zone] != "doing" {
		return nil
	}
	parts[zone] = "review"
	target := strings.Join(parts, "/")
	if _, err := os.Lstat(filepath.Join(board, filepath.FromSlash(target))); !os.IsNotExist(err) {
		return nil
	}
	status, ok := policy.Status("review")
	if !ok {
		return nil
	}
	patched, _, err := doc.SetStatusCell(status)
	if err != nil {
		return nil
	}
	change := &ReviewChange{Target: path.Join(tasksDirName(), target), After: "review", SourceSHA256: fmt.Sprintf("%x", sha256.Sum256(c.Raw)), ResultSHA256: fmt.Sprintf("%x", sha256.Sum256(patched)), PolicyDigest: pd}
	change.guard = taskstore.ReviewGuard{Source: c.TasksRel, Target: target, SourceSHA256: change.SourceSHA256, PolicyDigest: pd}
	// Bind the local checkout as well as the board selector, rule and full byte images.
	raw, _ := json.Marshal([]string{"task-improve/1", ProductWriter, board, c.ID, c.RepoRel(), change.Target, "doing", "review", pd, change.SourceSHA256, change.ResultSHA256})
	change.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return change
}

// ApplyReview recomputes the candidate; no serialized plan or user path is executed.
func ApplyReview(root, tracker, writer, id, digest, owner, token, request string) (taskstore.TransitionResult, error) {
	var zero taskstore.TransitionResult
	if tracker != "local" || writer != ProductWriter {
		return zero, fmt.Errorf("explicit local product writer required")
	}
	p, err := PlanImprovements(root, tracker, writer)
	if err != nil {
		return zero, err
	}
	for _, item := range p.Items {
		if item.ID == id && item.Review != nil && item.Review.Digest == digest {
			req := taskstore.TransitionRequest{ID: id, Owner: owner, Token: token, RequestID: request, From: "doing", To: "review"}
			return taskstore.TransitionToReview(filepath.Join(root, p.Board), req, item.Review.guard)
		}
	}
	return zero, fmt.Errorf("no matching review proposal; check current state or recover the original request")
}
