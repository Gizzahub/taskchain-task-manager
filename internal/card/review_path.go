package card

import (
	"errors"
	"gopkg.in/yaml.v3"
)

// ReviewReceiptPath reads the same effective mapping as the card decoder.
// A missing reference is optional. Empty, ambiguous or non-string values
// cannot identify a receipt for a new write.
func ReviewReceiptPath(raw []byte) (string, error) {
	fm, _, err := splitFrontmatter(raw)
	if err != nil {
		return "", err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(fm, &doc); err != nil {
		return "", err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return "", errors.New("invalid receipt frontmatter")
	}
	var fields map[string]any
	if err := doc.Decode(&fields); err != nil {
		return "", err
	}
	v, present := fields["quality-review-receipt"]
	if !present {
		return "", nil
	}
	nodes, err := effectiveFrontmatterNodes(doc.Content[0], "quality-review-receipt")
	path, ok := v.(string)
	if err != nil || len(nodes) != 1 || !ok || path == "" {
		return "", errors.New("invalid quality-review-receipt")
	}
	return path, nil
}
