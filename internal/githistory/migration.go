package githistory

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"github.com/Gizzahub/taskchain-task-manager/internal/cardid"
	"github.com/Gizzahub/taskchain-task-manager/internal/cardpath"
)

// Migration is a proposal against one immutable snapshot, never a reservation.
type Migration struct {
	Patch            string      `json:"patch,omitempty"`
	ReservationFloor *uint64     `json:"reservationFloor,omitempty"`
	Identities       []Identity  `json:"identities"`
	Ref              Ref         `json:"ref"`
	Cards            int         `json:"cards"`
	Changes          []Rename    `json:"changes"`
	References       []Reference `json:"references"`
}

// Identity records the stable legacy spelling, current owner and proposed ID.
type Identity struct {
	PlannedPath string `json:"plannedPath,omitempty"`
	Path        string `json:"path"`
	Legacy      string `json:"legacy,omitempty"`
	Current     string `json:"current"`
	Planned     string `json:"planned"`
}

// Resolve accepts either spelling before and after migration.
func (p *Migration) Resolve(raw string) (Identity, error) {
	key := identityKey(raw)
	for _, i := range p.Identities {
		if raw != "" && (raw == i.Legacy || key == identityKey(i.Current) || key == identityKey(i.Planned)) {
			return i, nil
		}
	}
	return Identity{}, fmt.Errorf("unknown migration identity %q", raw)
}

type Rename struct {
	Path string `json:"path"`
	From string `json:"from"`
	To   string `json:"to"`
}
type Reference struct {
	Source     string `json:"source"`
	Field      string `json:"field"`
	Target     string `json:"target"`
	NewSource  string `json:"newSource"`
	NewTarget  string `json:"newTarget"`
	Internal   bool   `json:"internal"`
	TargetKind string `json:"targetKind"`
}
type migrationCard struct {
	raw                      []byte
	path, id, prefix, legacy string
	links                    map[string][]string
}

// PlanMigration reads the exact object captured in the history report, never
// the caller's working tree or a ref looked up again after the scan.
func PlanMigration(ctx context.Context, repo, board, ref string, history Report) (*Migration, error) {
	return PlanWithReservations(ctx, repo, board, ref, history, false)
}

func PlanWithReservations(ctx context.Context, repo, board, ref string, history Report, useCE bool) (*Migration, error) {
	return PlanWithPatch(ctx, repo, board, ref, history, useCE, false)
}

func PlanWithPatch(ctx context.Context, repo, board, ref string, history Report, useCE, patch bool) (*Migration, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var selected Ref
	for _, r := range history.Refs {
		if r.Name == ref {
			selected = r
			break
		}
	}
	if !objectID.MatchString(selected.OID) {
		return nil, fmt.Errorf("ref %q not found in scanned history", ref)
	}
	s, err := newScanner(repo, board)
	if err != nil {
		return nil, err
	}
	if err = s.safe(ctx); err != nil {
		return nil, err
	}
	tree, err := s.run(ctx, "", "ls-tree", "-rz", "--full-tree", selected.OID, "--", s.board+"/")
	if err != nil {
		return nil, err
	}
	var cards []migrationCard
	var ids, archived []string
	for _, row := range strings.Split(string(tree), "\x00") {
		if row == "" {
			continue
		}
		meta, file, ok := strings.Cut(row, "\t")
		parts := strings.Fields(meta)
		if !ok || len(parts) != 3 || !objectID.MatchString(parts[2]) || !utf8.ValidString(file) {
			return nil, errors.New("invalid Git tree entry")
		}
		if !IsCardPath(file, s.board) {
			continue
		}
		zone, _, nested := strings.Cut(strings.TrimPrefix(file, s.board+"/"), "/")
		if zone == "_archive" || zone == "archive" {
			if parts[0] == "100644" || parts[0] == "100755" {
				archived = append(archived, parts[2])
			}
			continue
		}
		if !nested || parts[1] != "blob" || (parts[0] != "100644" && parts[0] != "100755") {
			return nil, fmt.Errorf("expected regular card in a zone: %s", file)
		}
		prefix := "TASK"
		switch zone {
		case "issue", "backlog", "plan":
			prefix = strings.ToUpper(zone)
		case "manual":
		default:
			if cardpath.WorkflowStatus(zone) == "" {
				return nil, fmt.Errorf("unsupported zone: %s", zone)
			}
		}
		cards = append(cards, migrationCard{path: file, prefix: prefix})
		ids = append(ids, parts[2])
	}
	if len(ids) == 0 {
		return nil, errors.New("no live cards in selected snapshot")
	}
	archive := declarationIndex{ids: map[string]bool{}}
	ids = append(ids, archived...)
	raw, err := s.run(ctx, strings.Join(ids, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	i := 0
	err = walkBlobs(raw, ids, func(body []byte) error {
		if i >= len(cards) {
			return archive.add(card.HistoricalID(body))
		}
		c := &cards[i]
		i++
		id, legacy, links, err := card.MigrationFields(body)
		if err != nil {
			return fmt.Errorf("%s: %w", c.path, err)
		}
		c.id, c.legacy, c.links = id, legacy, links
		if patch {
			c.raw = body
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var floor *uint64
	if useCE {
		n, err := s.reservationFloor(ctx)
		if err != nil {
			return nil, fmt.Errorf("CE reservations: %w", err)
		}
		floor = &n
	}
	p, err := proposeSnapshot(selected, history.IDs, cards, archive.ids, history.declared, floor)
	if err != nil {
		return nil, err
	}
	if patch {
		if err := p.renderPatch(cards); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func propose(ref Ref, history []string, cards []migrationCard) (*Migration, error) {
	return proposeSnapshot(ref, history, cards, nil, nil, nil)
}

func proposeSnapshot(ref Ref, history []string, cards []migrationCard, archive, declared map[string]bool, reserved *uint64) (*Migration, error) {
	p := &Migration{Ref: ref, Cards: len(cards), Changes: []Rename{}, References: []Reference{}}
	var floor uint64
	if reserved != nil {
		floor = *reserved
		p.ReservationFloor = reserved
	}
	// Reserve numerical space across kinds, even for an unresolved edge.
	observe := func(raw string) string {
		if id, err := cardid.Parse(raw); err == nil {
			floor = max(floor, id.Number)
			return id.Key()
		}
		return raw
	}
	for _, id := range history {
		observe(id)
	}
	owners := map[string]string{}
	for _, c := range cards {
		k := observe(c.id)
		if prev, ok := owners[k]; ok {
			return nil, fmt.Errorf("duplicate identity %s in %s and %s", k, prev, c.path)
		}
		owners[k] = c.path
		for _, list := range c.links {
			for _, v := range list {
				observe(v)
			}
		}
	}
	aliases := map[string]string{}
	for _, c := range cards {
		if c.legacy == "" {
			continue
		}
		_, curErr := cardid.Parse(c.id)
		_, taken := owners[c.legacy]
		if curErr != nil || !validLegacy(c.legacy) || taken || archive[c.legacy] {
			return nil, fmt.Errorf("ambiguous or invalid legacy-id %q in %s", c.legacy, c.path)
		}
		owners[c.legacy] = c.path
		aliases[c.legacy] = c.id
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].id < cards[j].id })
	renamed := map[string]string{}
	for _, c := range cards {
		if _, err := cardid.Parse(c.id); err == nil {
			continue
		}
		if !validLegacy(c.id) || archive[c.id] {
			return nil, fmt.Errorf("cannot preserve legacy-id %q in %s", c.id, c.path)
		}
		if floor >= cardid.MaxCardNumber {
			return nil, cardid.ErrNumberSpaceFull
		}
		floor++
		next := fmt.Sprintf("%s-%03d", c.prefix, floor)
		renamed[c.id] = next
		p.Changes = append(p.Changes, Rename{c.path, c.id, next})
	}
	translate := func(id string) string {
		if current, ok := aliases[id]; ok {
			return current
		}
		if s, ok := renamed[id]; ok {
			return s
		}
		return id
	}
	for _, c := range cards {
		legacy := c.legacy
		if _, ok := renamed[c.id]; ok {
			legacy = c.id
		}
		p.Identities = append(p.Identities, Identity{Path: c.path, Legacy: legacy, Current: c.id, Planned: translate(c.id)})
		var fields []string
		for key := range c.links {
			fields = append(fields, key)
		}
		sort.Strings(fields)
		for _, key := range fields {
			for _, target := range c.links[key] {
				kind := targetKind(key, target, owners, archive, declared)
				internal := kind == "active"
				next := target
				if internal {
					next = translate(target)
				}
				p.References = append(p.References, Reference{c.id, key, target, translate(c.id), next, internal, kind})
			}
		}
	}
	if err := p.verifyProjection(cards); err != nil {
		return nil, err
	}
	return p, nil
}

// verifyProjection checks the entire proposed graph against its source. Keep
// the original edge spelling even if two aliases resolve to the same owner.
func (p *Migration) verifyProjection(cards []migrationCard) error {
	if len(p.Identities) != len(cards) {
		return errors.New("migration identity count changed")
	}
	reverse := map[string]string{}
	forward := map[string]string{}
	for i, id := range p.Identities {
		key := identityKey(id.Planned)
		if _, exists := reverse[key]; exists || id.Current != cards[i].id || id.Path != cards[i].path {
			return fmt.Errorf("non-reversible identity %q", id.Planned)
		}
		reverse[key] = id.Current
		forward[identityKey(id.Current)] = id.Planned
		if id.Legacy != "" {
			forward[id.Legacy] = id.Planned
		}
	}
	type edge struct{ source, field, target string }
	counts := map[edge]int{}
	for _, c := range cards {
		for field, targets := range c.links {
			for _, target := range targets {
				counts[edge{c.id, field, target}]++
			}
		}
	}
	for _, r := range p.References {
		k := edge{r.Source, r.Field, r.Target}
		if counts[k] == 0 || reverse[identityKey(r.NewSource)] != r.Source {
			return fmt.Errorf("cannot reverse %s %s", r.Source, r.Field)
		}
		if r.Internal {
			planned, ok := forward[identityKey(r.Target)]
			if !ok || identityKey(planned) != identityKey(r.NewTarget) {
				return fmt.Errorf("migration target changed: %s", r.Target)
			}
		} else if r.NewTarget != r.Target {
			return fmt.Errorf("non-card reference changed: %s", r.Target)
		}
		counts[k]--
		if counts[k] == 0 {
			delete(counts, k)
		}
	}
	if len(counts) != 0 {
		return errors.New("migration lost references")
	}
	return nil
}

func identityKey(raw string) string {
	if id, err := cardid.Parse(raw); err == nil {
		return id.Key()
	}
	return raw
}

// Preserve the YAML string contract of existing legacy IDs. Only the
// explicit external-condition namespace and canonical names are reserved.
func validLegacy(name string) bool {
	_, err := cardid.Parse(name)
	return err != nil && name != "" && strings.TrimSpace(name) == name && !strings.HasPrefix(name, "external:")
}

var documentID = regexp.MustCompile(`^(ADR|REQ|CAP|SCENARIO)-[A-Za-z0-9][A-Za-z0-9._-]*$`)

func targetKind(field, raw string, owners map[string]string, archive, declared map[string]bool) string {
	if strings.HasPrefix(raw, "external:") {
		return "external"
	}
	if field == "deferred-until" {
		for _, layout := range []string{"2006-1-2", time.RFC3339Nano} {
			if _, err := time.Parse(layout, raw); err == nil {
				return "date"
			}
		}
	}
	key := identityKey(raw)
	if _, ok := owners[key]; ok {
		return "active"
	}
	if archive[key] {
		return "archive"
	}
	if declared[key] {
		return "history"
	}
	if documentID.MatchString(raw) {
		return "document"
	}
	if field == "discovered-in" && strings.ContainsAny(raw, " \t\n") {
		return "context"
	}
	return "unresolved"
}
