package taskflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Work is a read-only projection. No row is a claim or an execution permit.
type Work struct {
	ID               string            `json:"id"`
	Path             string            `json:"path"`
	Title            string            `json:"title"`
	Phase            string            `json:"phase"`
	State            string            `json:"state"`
	Reason           string            `json:"reason,omitempty"`
	Subject          string            `json:"subject,omitempty"`
	Owner            string            `json:"owner,omitempty"`
	Condition        string            `json:"condition,omitempty"`
	Next             string            `json:"next,omitempty"`
	Observed         string            `json:"observedAt,omitempty"`
	Detail           string            `json:"detail,omitempty"`
	Observations     []WorkObservation `json:"observations,omitempty"`
	ObservationError string            `json:"observationError,omitempty"`
}

// A producer publishes its current intent and reconciled observation together.
// The execution identity includes the provider, immutable inputs and retry.
type workKey struct {
	Source    string
	Run       string
	Attempt   uint64
	Candidate string
	Target    string
}

type workObservation struct {
	Key      workKey
	Result   string
	Observed time.Time
	Expires  time.Time
}

type workWait struct {
	DVA         *dvaRefs `yaml:"dva,omitempty"`
	Card        string
	Path        string
	Digest      string
	Reason      string
	Owner       string
	Condition   string
	Next        string
	Key         workKey
	Observation *workObservation
}

type workSnapshot struct {
	Provider   string `yaml:"provider,omitempty"`
	Version    int
	Repository string
	Waits      []workWait
}

func validWorkFields(fields ...string) bool {
	for _, s := range fields {
		if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "\r\n\x00") {
			return false
		}
	}
	return true
}

func workRepository(root string) (string, error) {
	repo := repositoryID(root)
	if repo == "unknown" {
		if _, err := os.Lstat(filepath.Join(root, ".ce", "task-runtime.yaml")); !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("work view: invalid repository declaration")
		}
		repo = os.Getenv("TASKCHAIN_WORK_REPOSITORY")
	}
	if !validWorkFields(repo) || repo == "unknown" {
		return "", fmt.Errorf("work view: missing repository identity")
	}
	return repo, nil
}

func loadWorkWaits(root string) (map[string]workWait, error) {
	path := filepath.Join(root, tasksDirName(), ".ce", "work-view.yaml")
	raw, err := readContainedRegularLimit(root, path, 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeWorkWaits(root, raw)
}

func decodeWorkWaits(root string, raw []byte) (map[string]workWait, error) {
	var doc workSnapshot
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("work view: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("work view: expected one document")
	}
	if !(doc.Version == 1 && doc.Provider == "" || doc.Version == 2 && doc.Provider == "dva/queue") || doc.Waits == nil || !validWorkFields(doc.Repository) {
		return nil, fmt.Errorf("work view: expected version 1 or 2, repository and waits")
	}
	repo, err := workRepository(root)
	if err != nil {
		return nil, err
	}
	if doc.Repository != repo {
		return nil, fmt.Errorf("work view: missing or mismatched repository identity")
	}
	waits := make(map[string]workWait, len(doc.Waits))
	for _, w := range doc.Waits {
		if !validWorkFields(w.Card, w.Path, w.Digest, w.Reason, w.Owner, w.Condition, w.Next, w.Key.Source, w.Key.Run, w.Key.Candidate, w.Key.Target) || w.Key.Attempt == 0 {
			return nil, fmt.Errorf("work view: incomplete wait for %q", w.Card)
		}
		if (doc.Version == 1 && w.DVA != nil) || (doc.Version == 2 && !w.validDVA()) {
			return nil, fmt.Errorf("work view: invalid provider binding for %q", w.Card)
		}
		if _, exists := waits[w.Card]; exists {
			return nil, fmt.Errorf("work view: duplicate wait for %q", w.Card)
		}
		waits[w.Card] = w
	}
	return waits, nil
}

func (r *Work) applyWait(c *Card, w workWait, now time.Time) {
	r.State = "unknown"
	if c.RepoRel() != w.Path || fmt.Sprintf("%x", sha256.Sum256(c.Raw)) != w.Digest {
		r.Detail = "card changed"
		return
	}
	r.Reason, r.Subject, r.Owner, r.Condition, r.Next = w.Reason, w.Key.Source+"/"+w.Key.Run, w.Owner, w.Condition, w.Next
	o := w.Observation
	if o == nil || o.Key != w.Key {
		r.Detail = "missing or mismatched observation"
		return
	}
	if !o.Observed.IsZero() {
		r.Observed = o.Observed.UTC().Format(time.RFC3339Nano)
	}
	if o.Observed.IsZero() || o.Observed.After(now) || !now.Before(o.Expires) {
		r.Detail = "invalid or expired observation"
		return
	}
	switch o.Result {
	case "pending":
		r.State = "waiting"
	case "satisfied":
		r.State = "ready-to-resume"
	case "failed":
		r.State = "blocked"
	default:
		r.Detail = "unconfirmed result"
	}
}

// Keep the single unmet reference separate from the formatted subject.
type projectedWork struct {
	Work
	prerequisite string
	held         bool
}

func workRow(c *Card, index *completionIndex, w workWait, now time.Time) projectedWork {
	r := projectedWork{Work: Work{ID: c.ID, Path: c.RepoRel(), Title: c.Title, Phase: c.Zone, State: c.Zone}}
	parts := strings.Split(c.TasksRel, "/")
	pos, _, ok := ZoneSegment(parts)
	if ok && (strings.EqualFold(parts[pos], "suspended") || strings.EqualFold(parts[pos], "suspend")) {
		r.Phase, r.State = "suspended", "suspended"
		return r
	}
	if c.Zone == "blocked" {
		r.Reason = c.Frontmatter["blocked-reason"]
		r.Condition = c.Frontmatter["unblock-condition"]
		r.Owner = c.Frontmatter["owner"]
		var missing []string
		if strings.TrimSpace(r.Reason) == "" {
			missing = append(missing, "blocked-reason")
		}
		if strings.TrimSpace(r.Condition) == "" {
			missing = append(missing, "unblock-condition")
		}
		if len(missing) > 0 {
			r.Detail = "missing blocker fields: " + strings.Join(missing, ", ")
		}
		return r
	}
	// The normal reader tolerates malformed legacy data. An absent or
	// unreadable dependency list must not silently permit a resumption.
	if w.Card != "" {
		fields, _, detected, err := parseCanonicalDocument(string(c.Raw))
		if err != nil || !detected || !validWorkDependencies(fields) {
			r.State, r.Detail = "unknown", "invalid card or dependencies"
			return r
		}
	}
	if gaps := index.gaps(c.DependsOn); !gaps.empty() {
		r.State = "waiting"
		r.Reason = "dependency"
		ids := gaps.Unmet
		if len(gaps.Dangling)+len(gaps.CaseMismatch) > 0 {
			r.State, r.Detail = "unknown", "unresolved dependency"
			ids = append(ids, gaps.Dangling...)
			ids = append(ids, gaps.CaseMismatch...)
		} else if len(ids) == 1 {
			r.prerequisite = ids[0]
		}
		r.Subject = strings.Join(ids, ", ")
		return r
	}
	if w.Card != "" {
		if c.Zone != "doing" && c.Zone != "review" {
			r.State, r.Detail = "unknown", "wait outside doing or review"
		} else {
			r.applyWait(c, w, now)
		}
	} else if (c.Zone == "todo" || c.Zone == "review") && len(c.Raw) > 0 {
		r.Detail, r.held = workCriteriaDetail(c)
	}
	return r
}

func workCriteriaDetail(c *Card) (detail string, held bool) {
	hold := todoRoutingHold(c)
	if hold == invalidTodoMetadata {
		return "", false
	}
	// Routing applies to starting work. Review shows the remaining checks.
	if c.Zone == "todo" && hold != "" {
		return hold, true
	}

	open := 0
	for _, criterion := range c.Criteria() {
		if criterion.Checked {
			continue
		}
		rest, ok := verifyBindingRest(criterion.Text)
		if !ok || !humanBindingRe.MatchString(rest) {
			return "", false
		}
		open++
	}
	if open == 0 {
		return "", false
	}
	return fmt.Sprintf("outstanding human checks: %d", open), false
}

func validWorkDependencies(fields map[string]yaml.Node) bool {
	for _, field := range []string{"depends-on", "dependencies"} {
		node, ok := fields[field]
		if !ok || node.Tag == "!!null" {
			continue
		}
		if node.Kind == yaml.ScalarNode && node.Tag == "!!str" && validWorkFields(node.Value) {
			continue
		}
		if node.Kind != yaml.SequenceNode {
			return false
		}
		for _, dep := range node.Content {
			if dep.Kind != yaml.ScalarNode || dep.Tag != "!!str" || !validWorkFields(dep.Value) {
				return false
			}
		}
	}
	return true
}

// WorkView uses the board reader's existing zone and dependency semantics.
// Only an explicit current observation can elevate in-flight work to resumable.
func WorkView(root string, cards []*Card, now time.Time) ([]Work, error) {
	waits, err := loadWorkWaits(root)
	if err != nil {
		return nil, err
	}
	rows, err := projectWork(cards, waits, now)
	if err != nil {
		return nil, err
	}
	if err = attachObservations(root, rows, now); err != nil {
		markObservationError(rows)
	}
	return rows, nil
}

func projectWork(cards []*Card, waits map[string]workWait, now time.Time) ([]Work, error) {
	index := buildCompletionIndex(cards)
	rows := make([]Work, 0)
	seen := map[string]bool{}
	prerequisites := map[string][]int{}
	labels := map[string]string{}
	for _, c := range cards {
		if c == nil || kindDir(c.TasksRel) != "" {
			continue
		}
		if storageDir(c.TasksRel) != "" || c.Zone == "done" {
			// An asynchronous producer can still list recently closed work.
			if _, linked := waits[c.ID]; linked {
				if seen[c.ID] {
					return nil, fmt.Errorf("work view: ambiguous card %q", c.ID)
				}
				seen[c.ID] = true
			}
			continue
		}
		if c.Zone == "" {
			continue
		}
		if c.ID != "" && seen[c.ID] && waits != nil {
			return nil, fmt.Errorf("work view: ambiguous card %q", c.ID)
		}
		seen[c.ID] = true
		row := workRow(c, index, waits[c.ID], now)
		if row.prerequisite != "" {
			prerequisites[row.prerequisite] = append(prerequisites[row.prerequisite], len(rows))
		}
		if row.Phase == "blocked" {
			labels[row.ID] = row.ID + " is blocked"
		} else if row.held {
			labels[row.ID] = row.ID + ": " + row.Detail
		}
		rows = append(rows, row.Work)
	}
	for id := range waits {
		if !seen[id] {
			return nil, fmt.Errorf("work view: no open card for %q", id)
		}
	}
	var aliases []cardIdentifiers
	for id, positions := range prerequisites {
		label := labels[id]
		if label == "" {
			continue
		}
		if aliases == nil {
			aliases = workDependencyAliases(cards)
		}
		if uniqueWorkDependency(aliases, id) {
			for _, pos := range positions {
				rows[pos].Detail = label
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].State == "ready-to-resume" && rows[j].State != "ready-to-resume" })
	return rows, nil
}

// The board also accepts filename, prefix and zero-padded aliases. Collect
// both identifiers once per card, including cards outside the work view.
func workDependencyAliases(cards []*Card) []cardIdentifiers {
	aliases := make([]cardIdentifiers, len(cards))
	for i, c := range cards {
		if c != nil {
			aliases[i].add(c.ID)
			// Match buildCompletionIndex even for repeated .md suffixes.
			aliases[i].add(strings.TrimSuffix(filepath.Base(c.RepoRel()), ".md"))
		}
	}
	return aliases
}

// The caller has already found a visible row with this exact ID.
func uniqueWorkDependency(aliases []cardIdentifiers, id string) bool {
	norm := normalizeCardID(id)
	if norm == "" {
		return false
	}
	found := false
	for _, a := range aliases {
		if depSatisfied(id, a.ids) || (norm != id && depSatisfied(norm, a.ids)) {
			if found {
				return false
			}
			found = true
		}
	}
	return found
}

func RenderWork(w io.Writer, rows []Work, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(struct {
			OutputVersion int    `json:"outputVersion"`
			Work          []Work `json:"work"`
		}{1, rows})
	}
	var b strings.Builder
	missing := 0
	for _, row := range rows {
		if row.ID == "" {
			missing++
		}
	}
	fmt.Fprintf(&b, "Work (%d)", len(rows))
	if missing > 0 {
		fmt.Fprintf(&b, " [%d without ID]", missing)
	}
	b.WriteByte('\n')
	for _, row := range rows {
		id := row.ID
		if id == "" {
			id = "(no ID)"
		}
		fmt.Fprintf(&b, "[%s] %s %s (%s)\n", row.State, id, row.Title, row.Path)
		for _, observation := range row.Observations {
			fmt.Fprintf(&b, "  observation: %s %s %s (%s) reason=%s observed=%s expires=%s head=%s base=%s\n", observation.Request, observation.Profile, observation.Status, observation.Next, observation.Reason, observation.ObservedAt, observation.ExpiresAt, observation.Head, observation.Base)
		}
		if row.ObservationError != "" {
			fmt.Fprintf(&b, "  observation error: %s\n", row.ObservationError)
		}
		for _, f := range [][2]string{{"reason", row.Reason}, {"subject", row.Subject}, {"owner", row.Owner}, {"condition", row.Condition}, {"next", row.Next}, {"observed", row.Observed}, {"detail", row.Detail}} {
			if f[1] != "" {
				fmt.Fprintf(&b, "  %s: %s\n", f[0], f[1])
			}
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
