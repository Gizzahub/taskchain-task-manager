package taskflow

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var originPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,199}$`)

func validOrigin(n yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!str" && originPattern.MatchString(n.Value)
}

type OriginMatch struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Status string `json:"status"`
	card   *Card
}

// FindOrigin is a snapshot, not a reservation. A partial walk cannot prove absence.
func FindOrigin(root, key string) ([]OriginMatch, error) {
	if !originPattern.MatchString(key) {
		return nil, fmt.Errorf("%w: --origin-key: expected 1-200 ASCII characters starting with a letter or digit and containing only letters, digits or ._:/@-", ErrNewCardInput)
	}
	policy, err := ActiveBoardPolicy(root)
	if err != nil {
		return nil, err
	}
	cards, err := findCardsInWithPolicy(root, tasksDirName(), false, &policy, false, true)
	if err != nil {
		return nil, err
	}
	matches := []OriginMatch{}
	for _, c := range cards {
		fields, _, _, err := parseCanonicalDocument(string(c.Raw))
		if err != nil {
			header, _, _ := strings.Cut(strings.TrimPrefix(strings.ReplaceAll(string(c.Raw), "\r\n", "\n"), "---\n"), "\n---")
			if strings.Contains(header, "origin-key") {
				return nil, fmt.Errorf("%w: %s: cannot parse origin-key: %v", ErrNewCardInput, c.RepoRel(), err)
			}
			continue
		}
		field, ok := fields["origin-key"]
		if !ok {
			continue
		}
		if !validOrigin(field) {
			return nil, fmt.Errorf("%w: %s: invalid origin-key", ErrNewCardInput, c.RepoRel())
		}
		if field.Value != key {
			continue
		}
		if c.ID == "" {
			return nil, fmt.Errorf("%w: %s: matching card has no ID", ErrNewCardInput, c.RepoRel())
		}
		status := string(c.Status)
		if status == "" {
			status = c.FMStatus
		}
		if status == "" {
			status = c.Frontmatter["state"]
		}
		matches = append(matches, OriginMatch{c.ID, c.RepoRel(), status, c})
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Path < matches[j].Path })
	return matches, nil
}

func existingOrigin(ctx context.Context, root, kind, key string) (*NewCardResult, error) {
	matches, err := FindOrigin(root, key)
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	if len(matches) > 1 {
		var refs []string
		for _, m := range matches {
			refs = append(refs, fmt.Sprintf("%s (%s)", m.ID, m.Path))
		}
		return nil, fmt.Errorf("%w: origin-key %q is carried by %d cards (%s)", ErrNewCardInput, key, len(matches), strings.Join(refs, ", "))
	}
	m := matches[0]
	if actual := cardKindForResolve(m.card); actual != kind {
		return nil, fmt.Errorf("%w: origin-key %q already belongs to %s card %s (%s), not a %s card", ErrNewCardInput, key, actual, m.ID, m.Path, kind)
	}
	result := &NewCardResult{ID: m.ID, Path: m.Path, Kind: kind, Existing: true}
	// Only storage is outside ValidateAll. Live cards need its corpus checks too.
	for _, part := range strings.Split(m.card.TasksRel, "/") {
		if IsStorageDir(part) {
			verdict := validateCard(ctx, root, tasksDirName(), m.card, buildCorpusIndex(root), &Citations{})
			result.ArchivedVerdict = &verdict
			break
		}
	}
	return result, nil
}
