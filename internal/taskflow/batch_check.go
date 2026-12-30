package taskflow

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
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
	boardDir            string
	report              *BatchCheckReport
	byID                map[string][]*Card
	byName              map[string][]*Card
	invalidDependencies map[*Card]bool
	readErr             error
}

// resolveBatchBoard accepts CLI-relative spellings but checks the physical
// directory before traversal. Never clean away a parent step across a link.
func resolveBatchBoard(root string) (string, error) {
	dir, err := ResolveTasksDir()
	if err != nil {
		return "", err
	}
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if part == ".." {
			return "", fmt.Errorf("open tasks tree: parent traversal in %q", dir)
		}
	}
	dir = filepath.Clean(dir)
	if dir == "." {
		// The CLI accepts the working directory itself as the board.
		info, err := os.Lstat(root)
		if err != nil {
			return "", fmt.Errorf("open tasks tree: %w", err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("open tasks tree: %s must be a directory without symlinks", root)
		}
		return dir, nil
	}
	if err := checkBoardDirectory(root, dir); err != nil {
		return "", fmt.Errorf("open tasks tree: %w", err)
	}
	return dir, nil
}

// CheckBatchProposal compares a proposal with the current board and collects
// every structural violation. It reads the board and changes nothing.
func CheckBatchProposal(root string, proposal *BatchProposal) (*BatchCheckReport, error) {
	dir, err := resolveBatchBoard(root)
	if err != nil {
		return nil, err
	}
	// Read one complete snapshot. The lenient reader can silently omit cards.
	cards, err := findCardsInWithPolicy(root, dir, false, nil, false, true)
	if err != nil {
		return nil, fmt.Errorf("read board: %w", err)
	}
	checker := indexBatchCards(filepath.ToSlash(dir), cards)
	if checker.readErr != nil {
		return nil, checker.readErr
	}
	return checker.check(proposal), nil
}

// batchID keeps the caller's spelling for reports but compares numeric IDs
// without padding everywhere a proposal refers to a card.
func batchID(id string) string {
	if strings.TrimSpace(id) != id {
		return id
	}
	if parsed, err := cardid.Parse(id); err == nil {
		return parsed.Key()
	}
	// Preserve legacy aliases outside the product ID vocabulary.
	if normalized := normalizeCardID(id); normalized != "" {
		return normalized
	}
	return id
}

// Planning checks the snapshot it already read. An unreadable scheduled card
// must still block that plan even though there is no separate error result.
func checkBatchCards(cards []*Card, proposal *BatchProposal) *BatchCheckReport {
	return indexBatchCards(tasksDirName(), cards).check(proposal)
}

// Use the same board spelling for every diagnostic in this snapshot.
func (c *batchChecker) cardPath(card *Card) string {
	return pathJoin(c.boardDir, card.TasksRel)
}

func indexBatchCards(dir string, cards []*Card) *batchChecker {
	c := &batchChecker{
		boardDir:            dir,
		report:              &BatchCheckReport{Violations: []BatchViolation{}, ReviewUnits: []BatchReviewUnit{}},
		byID:                map[string][]*Card{},
		byName:              map[string][]*Card{},
		invalidDependencies: map[*Card]bool{},
	}
	for _, card := range cards {
		fields, _, _, err := parseCanonicalDocument(string(card.Raw))
		if err != nil && c.readErr == nil {
			c.readErr = fmt.Errorf("read frontmatter %s: %w", c.cardPath(card), err)
		}
		if err != nil || !validWorkDependencies(fields) {
			c.invalidDependencies[card] = true
		}
		name := filepath.Base(card.TasksRel)
		c.byName[name] = append(c.byName[name], card)
		if card.ID != "" {
			key := batchID(card.ID)
			c.byID[key] = append(c.byID[key], card)
		}
	}
	return c
}

func (c *batchChecker) check(proposal *BatchProposal) *BatchCheckReport {
	c.checkPlacement(proposal)
	c.checkUnits(proposal)
	c.checkOrder(proposal)
	c.checkResidual(proposal)
	c.report.Valid = len(c.report.Violations) == 0
	return c.report
}

func (c *batchChecker) fail(code, subject, format string, args ...any) {
	c.report.Violations = append(c.report.Violations, BatchViolation{Code: code, Subject: subject, Message: fmt.Sprintf(format, args...)})
}

// resolve returns the one board card carrying id, or reports why it cannot.
func (c *batchChecker) resolve(id string) *Card {
	switch found := c.byID[batchID(id)]; len(found) {
	case 0:
		c.fail("card-unknown", id, "no card on the board has this id")
		return nil
	case 1:
		return found[0]
	default:
		paths := make([]string, len(found))
		for i, card := range found {
			paths[i] = c.cardPath(card)
		}
		c.fail("card-ambiguous", id, "several cards have this id: %s", strings.Join(paths, ", "))
		return nil
	}
}

// card is resolve without a second report for an id already judged.
func (c *batchChecker) card(id string) *Card {
	if found := c.byID[batchID(id)]; len(found) == 1 {
		return found[0]
	}
	return nil
}

// checkPlacement requires each input card in exactly one place.
func (c *batchChecker) checkPlacement(p *BatchProposal) {
	places := map[string][]string{}
	var order []string
	place := func(id, where string) {
		key := batchID(id)
		if places[key] == nil {
			order = append(order, id)
		}
		places[key] = append(places[key], where)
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
		unresolved[batchID(entry.Card)] = true
	}
	input := map[string]bool{}
	for _, declared := range p.Cards {
		key := batchID(declared.ID)
		if input[key] {
			c.fail("card-duplicate", declared.ID, "listed more than once in cards")
			continue
		}
		input[key] = true
		// An id that names no single card is a reason to leave it unresolved, and
		// must not hold back the units that do not use it.
		if !unresolved[key] {
			c.resolve(declared.ID)
		}
		c.checkBoundaryDeclared(declared.ID, declared.BatchBoundary)
		switch where := places[key]; {
		case len(where) == 0:
			c.fail("card-unplaced", declared.ID, "missing from units, excluded and unresolved")
		case len(where) > 1:
			c.fail("card-placed-twice", declared.ID, "placed more than once: %s", strings.Join(where, ", "))
		}
	}
	for _, id := range order {
		if !input[batchID(id)] {
			c.fail("card-undeclared", id, "placed in %s but not listed in cards", strings.Join(places[batchID(id)], ", "))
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
		boundaries[batchID(declared.ID)] = declared.BatchBoundary
	}
	labels := map[string]bool{}
	for _, unit := range p.Units {
		c.checkLabel("unit", unit.Label, labels)
		if len(unit.Cards) == 0 {
			c.fail("unit-empty", unit.Label, "a unit needs at least one card")
		}
		var members []batchMember
		for _, id := range uniqueBatchIDs(unit.Cards) {
			if boundary, ok := boundaries[batchID(id)]; ok {
				members = append(members, batchMember{id, boundary})
			}
			if card := c.card(id); card != nil {
				switch {
				case cardClosed(card):
					c.fail("card-closed", id, "already closed; it cannot be scheduled (%s)", c.cardPath(card))
				case card.Status == StatusBlocked || card.isBlockedIssue():
					c.fail("card-blocked", id, "the board blocks this card (%s)", c.cardPath(card))
				}
			}
		}
		c.checkGroup("unit", unit.Label, uniqueBatchIDs(unit.Cards), members, unit.Acceptance, unit.Evidence)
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
		member[batchID(id)] = true
	}
	for _, item := range evidence {
		if !member[batchID(item.Card)] {
			c.fail("evidence-foreign", label, "quotes %s, which is not part of this %s", item.Card, kind)
			continue
		}
		cited[batchID(item.Card)] = true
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
		if !cited[batchID(id)] {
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

func uniqueBatchIDs(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		key := batchID(value)
		if !seen[key] {
			seen[key] = true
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
	sequence = uniqueBatchIDs(sequence)

	position := map[string]int{}
	scheduled := map[*Card]string{}
	for i, id := range sequence {
		position[id] = i
		if card := c.card(id); card != nil {
			scheduled[card] = id
		}
	}

	edges := map[string][]string{}
	for _, id := range sequence {
		card := c.card(id)
		if card == nil {
			continue
		}
		if c.invalidDependencies[card] {
			c.fail("dependency-invalid", id, "malformed depends-on or dependencies in %s", c.cardPath(card))
		}
		for _, dep := range card.DependsOn {
			matches := c.prerequisites(dep)
			switch {
			case len(matches) == 0:
				c.fail("dependency-unknown", id, "depends on %s, which names no card on the board", dep)
			case len(matches) > 1:
				c.fail("dependency-ambiguous", id, "depends on %s, which names several cards", dep)
			case cardFinished(matches[0]):
				continue
			case scheduled[matches[0]] != "":
				edges[id] = append(edges[id], scheduled[matches[0]])
			default:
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
		for _, dep := range uniqueBatchIDs(edges[id]) {
			// Inside a cycle no order is right, and the cycle is already reported.
			if position[dep] >= position[id] && !reach[dep][id] {
				c.fail("dependency-order", id, "must come after %s", dep)
			}
		}
	}
}

// A card ID takes precedence over a legacy filename. A filename prefix
// alone cannot satisfy an ID or introduce another edge into the schedule.
func (c *batchChecker) prerequisites(dep string) []*Card {
	if name, ok := strings.CutPrefix(dep, "file:"); ok {
		cards := c.byName[name]
		if safeFileName.MatchString(name) && len(cards) == 1 && cards[0].ID == "" && closedFrontmatter(cards[0].Raw) {
			return cards
		}
		return nil
	}
	stem := strings.TrimSuffix(dep, ".md")
	if cards := c.byID[batchID(stem)]; len(cards) != 0 {
		return cards
	}
	return c.byName[stem+".md"]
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
		if sources[batchID(source.ID)] {
			c.fail("card-duplicate", source.ID, "listed more than once in residual")
			continue
		}
		sources[batchID(source.ID)] = true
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
		if batchID(criterion.To) == batchID(source.ID) {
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
func RenderBatchCheckText(w io.Writer, report *BatchCheckReport) error {
	var text strings.Builder
	for _, v := range report.Violations {
		fmt.Fprintf(&text, "%s %s: %s\n", v.Code, v.Subject, v.Message)
	}
	if report.Valid {
		fmt.Fprintln(&text, "structure: valid")
	} else {
		fmt.Fprintf(&text, "structure: %d violation(s)\n", len(report.Violations))
	}
	for _, unit := range report.ReviewUnits {
		label := unit.Label
		if unit.Criterion != 0 {
			label = fmt.Sprintf("%s criterion %d", label, unit.Criterion)
		}
		fmt.Fprintf(&text, "needs meaning review: %s %s (%s)\n", unit.Kind, label, strings.Join(unit.Cards, ", "))
	}
	n, err := io.WriteString(w, text.String())
	if err == nil && n != text.Len() {
		return io.ErrShortWrite
	}
	return err
}
