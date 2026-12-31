package taskflow

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
)

// Inspection is advisory. It neither asserts execution ownership nor evaluates bindings.
type Inspection struct {
	Version  int                 `json:"version"`
	Mode     string              `json:"mode"`
	Tracker  string              `json:"tracker"`
	Coverage string              `json:"coverage"`
	Board    string              `json:"board,omitempty"`
	Signals  []string            `json:"signals"`
	Cards    []ObservedCard      `json:"cards"`
	Findings []InspectionFinding `json:"findings"`
	Next     string              `json:"next"`
}
type ObservedCard struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Status   Status `json:"status"`
	Archived bool   `json:"archived"`
	Human    bool   `json:"human"`

	invalidMetadata bool
}
type InspectionFinding struct {
	Code     string `json:"code"`
	Path     string `json:"path"`
	Evidence string `json:"evidence"`
	Next     string `json:"next"`
}

func InspectBoard(root, tracker, mode string) (Inspection, error) {
	r := Inspection{Version: 1, Mode: mode, Tracker: tracker, Coverage: "not-scanned", Signals: []string{}, Cards: []ObservedCard{}, Findings: []InspectionFinding{}}
	switch tracker {
	case "external":
		r.Next = "Use the declared tracker and its writer."
		return r, nil
	case "none":
		r.Next = "Report in conversation without registration."
		return r, nil
	case "unknown", "local":
	default:
		return r, fmt.Errorf("unknown tracker selection")
	}
	// Look at top-level names only. Never open configuration, links or credential files.
	for _, name := range []string{"AGENTS.md", "ce-tasks.yaml", ".beads", "tasks", "monitors", "drills", "checklists", "dva.yml", ".github"} {
		info, err := os.Lstat(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return r, err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			r.Signals = append(r.Signals, name)
		}
	}
	if tracker == "unknown" {
		r.Next = "Confirm the tracker and writer from host policy before inspecting cards."
		return r, nil
	}
	dir, err := ResolveTasksDir()
	if err != nil {
		return r, err
	}
	if !filepath.IsLocal(dir) || filepath.Clean(dir) == "." {
		return r, fmt.Errorf("expected a board directory inside the repository")
	}
	if err := checkBoardDirectory(root, dir); err != nil {
		return r, err
	}
	cards, err := readCurrentBoard(root, func(view currentBoardView) ([]*Card, error) {
		return readIntakeView(root, view)
	})
	if err != nil {
		return r, err
	}
	return inspectCards(r, dir, cards, nil), nil
}

// A planner can retain eligible documents for this one snapshot. Plain
// inspection never retains card contents or exposes them in its result.
func inspectCards(r Inspection, dir string, cards []*Card, reviewDocs map[*Card]*card.Document) Inspection {
	r.Board = filepath.ToSlash(dir)
	r.Coverage = "local"
	r.Next = "Review the declared policies and remaining actions with the board owner."
	ids := map[string][]*Card{}
	keys := map[string][]*Card{}
	for _, c := range cards {
		// The lenient board reader flattens YAML strings and booleans. Use the
		// queue decoder before treating needs-human as a typed declaration.
		doc, err := card.Parse(c.Raw)
		human := card.HumanAssignment(c.Agent, c.ExecTier) || (err == nil && doc.NeedsHuman())
		if reviewDocs != nil && err == nil && !human && c.Status == StatusInProgress && doc.ExecutionMode() == "implementation" && doc.View().ID == c.ID {
			reviewDocs[c] = doc
		}
		r.Cards = append(r.Cards, ObservedCard{
			ID: c.ID, Path: c.RepoRel(), Status: c.Status, Archived: storageDir(c.TasksRel) != "",
			Human:           human,
			invalidMetadata: err != nil,
		})
		if id, err := cardid.Parse(c.ID); err == nil {
			ids[id.Key()] = append(ids[id.Key()], c)
		}
		if k := c.Frontmatter["origin-key"]; k != "" {
			keys[k] = append(keys[k], c)
		}
	}
	if r.Mode == "diagnose" {
		for i, c := range cards {
			r.diagnose(c, r.Cards[i], ids, keys)
		}
	}
	return r
}

func (r *Inspection) diagnose(c *Card, obs ObservedCard, ids, keys map[string][]*Card) {
	add := func(code, evidence, next string) {
		r.Findings = append(r.Findings, InspectionFinding{code, obs.Path, evidence, next})
	}
	_, _, _, parseErr := parseCanonicalDocument(string(c.Raw))
	if parseErr != nil || obs.invalidMetadata {
		add("invalid-frontmatter", "Card metadata could not be parsed", "Repair the metadata before interpreting the card.")
		if parseErr != nil {
			return
		}
		// Typed routing errors leave scalar identities readable. Only report
		// collisions below, never infer work from the invalid metadata.
	}
	if id, err := cardid.Parse(c.ID); err != nil {
		if !obs.invalidMetadata {
			add("invalid-id", "Missing or invalid card identity", "Verify the original record before referencing it.")
		}
	} else if len(ids[id.Key()]) > 1 {
		add("duplicate-id", id.Key(), "Resolve the identity collision before selecting work.")
	}
	if matches := keys[c.Frontmatter["origin-key"]]; len(matches) > 1 {
		add("duplicate-origin", fmt.Sprintf("%d cards share this origin", len(matches)), "Compare causes and archived records before registration.")
	}
	if obs.invalidMetadata || obs.Archived || c.Status == StatusDone || c.Status == StatusCancelled {
		return
	}
	if obs.Human && c.ExecTier != "" && c.ExecTier != "human" {
		add("human-execution-tier", "Human assignee and execution tier", "Verify host routing and keep human work outside automated execution.")
	}
	for _, ref := range c.DependsOn {
		id, err := cardid.Parse(ref)
		if err != nil {
			continue
		} // External or host-specific identifiers are not local evidence.
		matches := ids[id.Key()]
		if len(matches) == 0 {
			add("dependency-not-seen", id.Key(), "Check the dependency scope and source board.")
		}
		if c.Status == StatusBlocked && len(matches) == 1 && matches[0].Status == StatusDone {
			add("completed-dependency", id.Key(), "Recheck the blocker and any other prerequisites.")
		}
	}
	if obs.Human || (c.Status != StatusBlocked && c.Status != StatusInProgress && c.Status != StatusPending) {
		return
	}
	human, open, checked := 0, 0, 0
	bindings := map[string]bool{}
	for _, cr := range c.Criteria() {
		if cr.Checked {
			checked++
			continue
		}
		open++
		if rest, ok := verifyBindingRest(cr.Text); ok && humanBindingRe.MatchString(rest) {
			human++
		}
		if cr.Command != "" {
			if bindings[cr.Command] {
				add("repeated-check", fmt.Sprintf("Repeated binding at body line %d", cr.Line), "Compare inputs and required stages before reusing evidence.")
			}
			bindings[cr.Command] = true
		}
	}
	if open > 0 && human == open {
		add("human-verification-only", fmt.Sprintf("%d outstanding human checks", open), "Confirm implementation evidence and consider review. Preserve unchecked criteria.")
	} else if checked > 0 && open > 0 {
		add("partial-criteria", fmt.Sprintf("%d checked, %d outstanding", checked, open), "Classify remaining actions before scheduling more implementation.")
	}
}
