package taskflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var originKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,199}$`)

// ValidateOriginKey applies the same grammar to requests and stored keys.
func ValidateOriginKey(key string) error {
	if !originKeyPattern.MatchString(key) {
		return fmt.Errorf("expected 1–200 ASCII letters, digits or ._:/@-, starting with a letter or digit")
	}
	return nil
}

// checkBoardDirectory verifies every component before walking the board.
func checkBoardDirectory(root, dir string) error {
	if err := captureBoardPath(filepath.ToSlash(dir)); err != nil {
		return err
	}
	current := root
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("open board: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("open board: %s must be a directory without symlinks", current)
		}
	}
	return nil
}

// ReadIntakeCards includes archives and refuses partial reads. A skipped card
// could hide an existing key, so intake cannot use the lenient list reader.
func ReadIntakeCards(root string) ([]*Card, error) {
	dir, err := ResolveTasksDir()
	if err != nil {
		return nil, err
	}
	if err := checkBoardDirectory(root, dir); err != nil {
		return nil, err
	}
	policy, err := ActiveBoardPolicy(root)
	if err != nil {
		return nil, err
	}
	return readIntakeView(root, currentBoardView{dir: dir, policy: policy})
}

func readIntakeView(root string, view currentBoardView) ([]*Card, error) {
	cards, err := findCardsInWithPolicy(root, view.dir, false, &view.policy, view.profile.Selected(), true)
	if err != nil {
		return nil, fmt.Errorf("read board: %w", err)
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].TasksRel < cards[j].TasksRel })
	return cards, nil
}

// FindOriginKey returns every exact string match, including archived cards.
func FindOriginKey(root, key string) ([]*Card, error) {
	if err := ValidateOriginKey(key); err != nil {
		return nil, fmt.Errorf("%w: --origin-key: %v", ErrNewCardInput, err)
	}
	cards, err := ReadIntakeCards(root)
	if err != nil {
		return nil, err
	}
	var matches []*Card
	for _, card := range cards {
		fields, _, _, err := parseCanonicalDocument(string(card.Raw))
		if err != nil {
			if carriesOriginKey(card.Raw, key) {
				return nil, fmt.Errorf("%w: %s carries origin-key %q but its frontmatter does not parse: %v", ErrNewCardInput, card.RepoRel(), key, err)
			}
			continue
		}
		node := fields["origin-key"]
		if node.Kind == yaml.ScalarNode && node.Tag == "!!str" && node.Value == key {
			matches = append(matches, card)
		}
	}
	return matches, nil
}

// Check only the frontmatter of a malformed card. A matching line in its
// Markdown body must not turn an unrelated parse error into a duplicate.
func carriesOriginKey(raw []byte, key string) bool {
	lines := strings.Split(string(raw), "\n")
	for _, line := range lines[1:] {
		if closingFence(line) {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok || strings.Trim(strings.TrimSpace(name), "'\"") != "origin-key" {
			continue
		}
		value, _, _ = strings.Cut(value, "#")
		if strings.Trim(strings.TrimSpace(value), "'\"") == key {
			return true
		}
	}
	return false
}

func existingOriginCard(root, key, kind string) (*NewCardResult, error) {
	matches, err := FindOriginKey(root, key)
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	if len(matches) > 1 {
		locations := make([]string, len(matches))
		for i, card := range matches {
			locations[i] = fmt.Sprintf("%s (%s)", card.ID, card.RepoRel())
		}
		return nil, fmt.Errorf("%w: origin-key %q is carried by %d cards (%s); an origin key must name one card", ErrNewCardInput, key, len(matches), strings.Join(locations, ", "))
	}
	card := matches[0]
	if actual := cardKind(card); actual != kind {
		return nil, fmt.Errorf("%w: origin-key %q already belongs to %s card %s (%s), not a %s card", ErrNewCardInput, key, actual, card.ID, card.RepoRel(), kind)
	}
	return &NewCardResult{Path: card.RepoRel(), ID: card.ID, Kind: kind, Content: string(card.Raw), Existing: true}, nil
}

// ValidateExistingCard checks a keyed result, including archival replays that
// whole-board validation omits. A new request must preserve the same
// criterion checks on a live card. Lookup and inspection never call this path.
func ValidateExistingCard(ctx context.Context, root, path string) (ValidationResult, error) {
	cards, err := ReadIntakeCards(root)
	if err != nil {
		return ValidationResult{}, err
	}
	tasksDir := tasksDirName()
	for _, card := range cards {
		if pathJoin(tasksDir, card.TasksRel) == path {
			archived := storageDir(card.TasksRel) != ""
			if !archived {
				// Lookup needs the entire board, but live validation uses the
				// same plan membership as ValidateAll, excluding storage.
				cards = slices.DeleteFunc(cards, func(c *Card) bool {
					return storageDir(c.TasksRel) != ""
				})
			}
			result := validateCard(ctx, root, tasksDir, card, buildCorpusIndex(root), &Citations{}, cardCheck{skipVacuousProbe: archived})
			results := []ValidationResult{result}
			reportInvalidPlanMetadata(buildPlanMetadataCensus(tasksDir, cards), results)
			return results[0], nil
		}
	}
	return ValidationResult{}, fmt.Errorf("card %s not found on re-read", path)
}
