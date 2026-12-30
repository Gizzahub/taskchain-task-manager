package taskflow

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/outputformat"
)

// BatchViolation is one structural fault. Code is stable for callers; Subject
// names the card, unit or new card at fault.
type BatchViolation struct {
	Code    string `json:"code"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

// BatchReviewUnit is one item whose meaning this check cannot judge: a unit of
// several cards, any new card, or a criterion called linked or satisfied.
// Criterion is set for the last two and counts from 1.
type BatchReviewUnit struct {
	Kind  string   `json:"kind"`
	Label string   `json:"label"`
	Cards []string `json:"cards"`

	Criterion int `json:"criterion,omitempty"`
}

// BatchCheckReport is the result of one check. Valid means the structure is
// sound, never that the grouped cards belong together.
type BatchCheckReport struct {
	Valid       bool              `json:"valid"`
	Violations  []BatchViolation  `json:"violations"`
	ReviewUnits []BatchReviewUnit `json:"reviewUnits"`
}

type batchChecker struct {
	report *BatchCheckReport
	byID   map[string][]*Card
	index  *completionIndex
}

// CheckBatchProposal compares a proposal with the current board and collects
// every structural violation. It reads the board and changes nothing.
func CheckBatchProposal(root string, proposal *BatchProposal) (*BatchCheckReport, error) {
	if err := requireReadableBoard(root); err != nil {
		return nil, err
	}
	cards, err := FindCards(root, false)
	if err != nil {
		return nil, fmt.Errorf("read board: %w", err)
	}
	return checkBatchCards(cards, proposal), nil
}

// checkBatchCards lets a caller check exactly the snapshot used to plan.
func checkBatchCards(cards []*Card, proposal *BatchProposal) *BatchCheckReport {
	c := &batchChecker{
		report: &BatchCheckReport{Violations: []BatchViolation{}, ReviewUnits: []BatchReviewUnit{}},
		byID:   map[string][]*Card{},
		index:  buildCompletionIndex(cards),
	}
	for _, card := range cards {
		if card.ID != "" {
			c.byID[card.ID] = append(c.byID[card.ID], card)
		}
	}
	c.checkPlacement(proposal)
	c.checkUnits(proposal)
	c.checkOrder(proposal)
	c.checkResidual(proposal)
	c.report.Valid = len(c.report.Violations) == 0
	return c.report
}

// requireReadableBoard refuses a board FindCards would read only in part.
// That walk skips unreadable entries, which here would turn a hidden card into
// a false "unknown card" or hide a second card with the same id.
func requireReadableBoard(root string) error {
	board := filepath.Join(root, tasksDirName())
	info, err := os.Stat(board)
	if err != nil {
		return fmt.Errorf("open tasks tree: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("open tasks tree: %s is not a directory", board)
	}
	err = filepath.WalkDir(board, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".ce" || entry.Name() == "evidence" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(entry.Name()) != ".md" {
			return nil
		}
		_, err = os.ReadFile(path)
		return err
	})
	if err != nil {
		return fmt.Errorf("read tasks tree: %w", err)
	}
	return nil
}

func (c *batchChecker) fail(code, subject, format string, args ...any) {
	c.report.Violations = append(c.report.Violations, BatchViolation{Code: code, Subject: subject, Message: fmt.Sprintf(format, args...)})
}

// resolve returns the one board card carrying id, or reports why it cannot.
func (c *batchChecker) resolve(id string) *Card {
	switch found := c.byID[id]; len(found) {
	case 0:
		c.fail("card-unknown", id, "no card on the board has this id")
		return nil
	case 1:
		return found[0]
	default:
		paths := make([]string, len(found))
		for i, card := range found {
			paths[i] = card.RepoRel()
		}
		c.fail("card-ambiguous", id, "several cards have this id: %s", strings.Join(paths, ", "))
		return nil
	}
}

// card is resolve without a second report for an id already judged.
func (c *batchChecker) card(id string) *Card {
	if found := c.byID[id]; len(found) == 1 {
		return found[0]
	}
	return nil
}

// checkPlacement requires each input card in exactly one place.
func (c *batchChecker) checkPlacement(p *BatchProposal) {
	places := map[string][]string{}
	var order []string
	place := func(id, where string) {
		if places[id] == nil {
			order = append(order, id)
		}
		places[id] = append(places[id], where)
	}
	for _, unit := range p.Units {
		for _, id := range unit.Cards {
			place(id, "unit "+unit.Label)
		}
	}
	for _, list := range []struct {
		name    string
		entries []BatchUnplaced
	}{{"excluded", p.Excluded}, {"unresolved", p.Unresolved}} {
		for _, entry := range list.entries {
			place(entry.Card, list.name)
			if strings.TrimSpace(entry.Reason) == "" {
				c.fail("reason-missing", entry.Card, "%s needs a reason", list.name)
			}
		}
	}

	unresolved := map[string]bool{}
	for _, entry := range p.Unresolved {
		unresolved[entry.Card] = true
	}
	input := map[string]bool{}
	for _, declared := range p.Cards {
		if input[declared.ID] {
			c.fail("card-duplicate", declared.ID, "listed more than once in cards")
			continue
		}
		input[declared.ID] = true
		// An id that names no single card is a reason to leave it unresolved, and
		// must not hold back the units that do not use it.
		if !unresolved[declared.ID] {
			c.resolve(declared.ID)
		}
		c.checkBoundaryDeclared(declared.ID, declared.BatchBoundary)
		switch where := places[declared.ID]; {
		case len(where) == 0:
			c.fail("card-unplaced", declared.ID, "missing from units, excluded and unresolved")
		case len(where) > 1:
			c.fail("card-placed-twice", declared.ID, "placed more than once: %s", strings.Join(where, ", "))
		}
	}
	for _, id := range order {
		if !input[id] {
			c.fail("card-undeclared", id, "placed in %s but not listed in cards", strings.Join(places[id], ", "))
		}
	}
}

func (c *batchChecker) checkBoundaryDeclared(subject string, b BatchBoundary) {
	if strings.TrimSpace(b.Repository) == "" || strings.TrimSpace(b.Target) == "" {
		c.fail("boundary-missing", subject, "repository and target are required")
	}
}

func (c *batchChecker) checkUnits(p *BatchProposal) {
	boundaries := map[string]BatchBoundary{}
	for _, declared := range p.Cards {
		boundaries[declared.ID] = declared.BatchBoundary
	}
	labels := map[string]bool{}
	for _, unit := range p.Units {
		c.checkLabel("unit", unit.Label, labels)
		if len(unit.Cards) == 0 {
			c.fail("unit-empty", unit.Label, "a unit needs at least one card")
		}
		var members []batchMember
		for _, id := range uniqueStrings(unit.Cards) {
			if boundary, ok := boundaries[id]; ok {
				members = append(members, batchMember{id, boundary})
			}
			if card := c.card(id); card != nil {
				switch {
				case cardClosed(card):
					c.fail("card-closed", id, "already closed; it cannot be scheduled (%s)", card.RepoRel())
				case card.Status == StatusBlocked || card.isBlockedIssue():
					c.fail("card-blocked", id, "the board blocks this card (%s)", card.RepoRel())
				}
			}
		}
		c.checkGroup("unit", unit.Label, uniqueStrings(unit.Cards), members, unit.Acceptance, unit.Evidence)
	}
}

func (c *batchChecker) checkLabel(kind, label string, seen map[string]bool) {
	if strings.TrimSpace(label) == "" {
		c.fail("label-missing", label, "every %s needs a label", kind)
	} else if seen[label] {
		c.fail("label-duplicate", label, "more than one %s uses this label", kind)
	}
	seen[label] = true
}

type batchMember struct {
	id       string
	boundary BatchBoundary
}

// checkGroup applies the rules a grouping of two or more cards must meet, for
// units and for new cards that take criteria from several sources.
func (c *batchChecker) checkGroup(kind, label string, ids []string, members []batchMember, acceptance string, evidence []BatchEvidence) {
	if len(members) > 1 {
		first := members[0]
		for _, member := range members[1:] {
			if diff := boundaryDifference(first.boundary, member.boundary); len(diff) > 0 {
				c.fail("boundary-mixed", label, "%s and %s differ in %s", first.id, member.id, strings.Join(diff, ", "))
			}
		}
	}

	cited := map[string]bool{}
	member := map[string]bool{}
	for _, id := range ids {
		member[id] = true
	}
	for _, item := range evidence {
		if !member[item.Card] {
			c.fail("evidence-foreign", label, "quotes %s, which is not part of this %s", item.Card, kind)
			continue
		}
		cited[item.Card] = true
		card := c.card(item.Card)
		if card == nil {
			continue
		}
		quote := foldSpace(item.Quote)
		if quote == "" {
			c.fail("evidence-empty", label, "the quote for %s is empty", item.Card)
		} else if !strings.Contains(foldSpace(string(card.Raw)), quote) {
			c.fail("evidence-not-found", label, "%s does not contain the quoted text %q", item.Card, item.Quote)
		}
	}
	if len(ids) > 1 || kind == "newCard" {
		c.report.ReviewUnits = append(c.report.ReviewUnits, BatchReviewUnit{Kind: kind, Label: label, Cards: ids})
	}
	if len(ids) < 2 {
		return
	}
	if strings.TrimSpace(acceptance) == "" {
		c.fail("acceptance-missing", label, "a %s with several cards needs their shared acceptance", kind)
	}
	for _, id := range ids {
		if !cited[id] {
			c.fail("evidence-missing", label, "no quote from %s supports this grouping", id)
		}
	}
}

// cardClosed reports whether no further work can be placed on the card. An
// issue resolved in place counts, although it does not satisfy depends-on.
func cardClosed(card *Card) bool {
	return cardFinished(card) || card.Status == StatusCancelled || card.isResolvedIssue()
}

func boundaryDifference(a, b BatchBoundary) []string {
	var diff []string
	if a.Repository != b.Repository {
		diff = append(diff, "repository")
	}
	if a.Target != b.Target {
		diff = append(diff, "target")
	}
	if !sameOptional(a.Permission, b.Permission) {
		diff = append(diff, "permission")
	}
	if !sameOptional(a.Recovery, b.Recovery) {
		diff = append(diff, "recovery")
	}
	return diff
}

func sameOptional(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func foldSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

// checkOrder compares the proposed sequence with the board's depends-on. The
// order of units, then of cards within a unit, is the execution order.
func (c *batchChecker) checkOrder(p *BatchProposal) {
	var sequence []string
	for _, unit := range p.Units {
		sequence = append(sequence, unit.Cards...)
	}
	sequence = uniqueStrings(sequence)

	position := map[string]int{}
	identity := map[string]*completionIndex{}
	for i, id := range sequence {
		position[id] = i
		if card := c.card(id); card != nil {
			identity[id] = buildCompletionIndex([]*Card{card})
		}
	}

	edges := map[string][]string{}
	for _, id := range sequence {
		card := c.card(id)
		if card == nil {
			continue
		}
		var deps []string
		for _, dep := range card.DependsOn {
			// The completion index accepts any finished card carrying the id, so a
			// shared id would pass while the intended prerequisite is still open.
			if c.sharedID(dep) {
				c.fail("dependency-ambiguous", id, "depends on %s, which several cards use as their id", dep)
				continue
			}
			deps = append(deps, dep)
		}
		gaps := c.index.gaps(deps)
		for _, dep := range append(append([]string{}, gaps.Dangling...), gaps.CaseMismatch...) {
			c.fail("dependency-unknown", id, "depends on %s, which names no card on the board", dep)
		}
		for _, dep := range gaps.Unmet {
			scheduled := false
			for _, other := range sequence {
				if identity[other] != nil && identity[other].known.matches(dep) {
					scheduled = true
					edges[id] = append(edges[id], other)
				}
			}
			if !scheduled {
				c.fail("dependency-unscheduled", id, "depends on %s, which is unfinished and not scheduled", dep)
			}
		}
	}

	reach := map[string]map[string]bool{}
	for _, id := range sequence {
		reach[id] = reachableFrom(id, edges)
	}
	inCycle := map[string]bool{}
	for _, id := range sequence {
		if inCycle[id] || !reach[id][id] {
			continue
		}
		var members []string
		for _, other := range sequence {
			if reach[id][other] && reach[other][id] {
				members = append(members, other)
				inCycle[other] = true
			}
		}
		sort.Strings(members)
		c.fail("dependency-cycle", members[0], "cards depend on each other: %s", strings.Join(members, ", "))
	}
	for _, id := range sequence {
		for _, dep := range uniqueStrings(edges[id]) {
			// Inside a cycle no order is right, and the cycle is already reported.
			if position[dep] >= position[id] && !reach[dep][id] {
				c.fail("dependency-order", id, "must come after %s", dep)
			}
		}
	}
}

// sharedID reports whether several cards carry the id dep names, treating
// zero-padded spellings as the same id.
func (c *batchChecker) sharedID(dep string) bool {
	dep = strings.TrimSuffix(strings.TrimSpace(dep), ".md")
	norm := normalizeCardID(dep)
	count := 0
	for id, cards := range c.byID {
		if id == dep || (norm != "" && normalizeCardID(id) == norm) {
			count += len(cards)
		}
	}
	return count > 1
}

// reachableFrom returns every card start leads to. It holds start itself only
// when start lies on a cycle.
func reachableFrom(start string, edges map[string][]string) map[string]bool {
	seen := map[string]bool{}
	stack := append([]string(nil), edges[start]...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !seen[id] {
			seen[id] = true
			stack = append(stack, edges[id]...)
		}
	}
	return seen
}

// checkResidual requires each criterion of a partial card exactly once.
func (c *batchChecker) checkResidual(p *BatchProposal) {
	declared := map[string]bool{}
	for _, card := range p.NewCards {
		c.checkLabel("new card", card.Label, declared)
	}
	receives := map[string][]batchMember{}
	sources := map[string]bool{}
	for _, source := range p.Residual {
		if sources[source.ID] {
			c.fail("card-duplicate", source.ID, "listed more than once in residual")
			continue
		}
		sources[source.ID] = true
		c.checkBoundaryDeclared(source.ID, source.BatchBoundary)
		if card := c.resolve(source.ID); card != nil {
			c.checkCriterionCoverage(source, len(card.Criteria()))
		}
		for _, criterion := range source.Criteria {
			c.checkCriterionTarget(source, criterion, declared)
			if criterion.State == ResidualAssigned {
				list := receives[criterion.To]
				if len(list) == 0 || list[len(list)-1].id != source.ID {
					receives[criterion.To] = append(list, batchMember{source.ID, source.BatchBoundary})
				}
			}
		}
	}
	checked := map[string]bool{}
	for _, card := range p.NewCards {
		if checked[card.Label] {
			continue
		}
		checked[card.Label] = true
		members := receives[card.Label]
		if len(members) == 0 {
			c.fail("new-card-empty", card.Label, "no criterion is assigned to this new card")
		}
		ids := make([]string, len(members))
		for i, member := range members {
			ids[i] = member.id
		}
		c.checkGroup("newCard", card.Label, ids, members, card.Acceptance, card.Evidence)
	}
}

func (c *batchChecker) checkCriterionCoverage(source ResidualSource, total int) {
	if total == 0 {
		c.fail("criteria-none", source.ID, "the card has no completion criteria to account for")
	}
	count := map[int]int{}
	for _, criterion := range source.Criteria {
		if criterion.Index < 1 || criterion.Index > total {
			c.fail("criterion-unknown", source.ID, "criterion %d does not exist; the card has %d", criterion.Index, total)
			continue
		}
		count[criterion.Index]++
	}
	for i := 1; i <= total; i++ {
		switch {
		case count[i] == 0:
			c.fail("criterion-unplaced", source.ID, "criterion %d is not accounted for", i)
		case count[i] > 1:
			c.fail("criterion-placed-twice", source.ID, "criterion %d is accounted for %d times", i, count[i])
		}
	}
}

func (c *batchChecker) checkCriterionTarget(source ResidualSource, criterion ResidualCriterion, newCards map[string]bool) {
	review := BatchReviewUnit{Kind: criterion.State, Label: source.ID, Cards: []string{source.ID}, Criterion: criterion.Index}
	switch criterion.State {
	case ResidualSatisfied:
		c.report.ReviewUnits = append(c.report.ReviewUnits, review)
		if criterion.To != "" {
			c.fail("criterion-target", source.ID, "satisfied criterion %d must not name a target", criterion.Index)
		}
	case ResidualAssigned:
		if !newCards[criterion.To] {
			c.fail("criterion-target", source.ID, "criterion %d is assigned to undeclared new card %q", criterion.Index, criterion.To)
		}
	case ResidualLinked:
		review.Cards = append(review.Cards, criterion.To)
		c.report.ReviewUnits = append(c.report.ReviewUnits, review)
		if criterion.To == source.ID {
			c.fail("criterion-target", source.ID, "criterion %d links back to its own card", criterion.Index)
			return
		}
		if card := c.resolve(criterion.To); card != nil && cardClosed(card) {
			c.fail("criterion-target", source.ID, "criterion %d links to closed card %s", criterion.Index, criterion.To)
		}
	}
}

// RenderBatchCheckJSON writes the report as one JSON document.
func RenderBatchCheckJSON(w io.Writer, report *BatchCheckReport) error {
	return outputformat.Encode(w, report)
}

// RenderBatchCheckText writes the report for a person.
func RenderBatchCheckText(w io.Writer, report *BatchCheckReport) {
	for _, v := range report.Violations {
		fmt.Fprintf(w, "%s %s: %s\n", v.Code, v.Subject, v.Message)
	}
	if report.Valid {
		fmt.Fprintln(w, "structure: valid")
	} else {
		fmt.Fprintf(w, "structure: %d violation(s)\n", len(report.Violations))
	}
	for _, unit := range report.ReviewUnits {
		label := unit.Label
		if unit.Criterion != 0 {
			label = fmt.Sprintf("%s criterion %d", label, unit.Criterion)
		}
		fmt.Fprintf(w, "needs meaning review: %s %s (%s)\n", unit.Kind, label, strings.Join(unit.Cards, ", "))
	}
}
