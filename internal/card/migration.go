package card

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// MigrationFields reads only identity and relation metadata. In particular,
// migrating a legacy card does not require its other fields to be canonical.
func MigrationFields(raw []byte) (string, string, map[string][]string, error) {
	fm, _, err := splitFrontmatter(raw)
	if err != nil {
		return "", "", nil, err
	}
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal(fm, &fields); err != nil {
		return "", "", nil, err
	}
	id, ok := relationString(fields["id"], false)
	if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id {
		return "", "", nil, fmt.Errorf("expected a nonempty string id without surrounding spaces")
	}
	links := map[string][]string{}
	for _, key := range []string{"depends-on", "blocks", "blocked-on", "parent", "children", "related", "deferred-until", "discovered-in", "promoted-to"} {
		value, exists := fields[key]
		if !exists || value.ShortTag() == "!!null" {
			continue
		}
		values := []*yaml.Node{&value}
		if value.Kind == yaml.SequenceNode {
			values = value.Content
		}
		for _, v := range values {
			s, ok := relationString(*v, key == "deferred-until")
			if !ok || strings.TrimSpace(s) == "" || s != strings.TrimSpace(s) {
				return "", "", nil, fmt.Errorf("invalid %s reference", key)
			}
			links[key] = append(links[key], s)
		}
	}
	var legacy string
	if n, exists := fields["legacy-id"]; exists {
		legacy, ok = relationString(n, false)
		if !ok || legacy == "" || strings.TrimSpace(legacy) != legacy {
			return "", "", nil, fmt.Errorf("invalid legacy-id")
		}
	}
	return id, legacy, links, nil
}

func relationString(n yaml.Node, allowDate bool) (string, bool) {
	return n.Value, n.Kind == yaml.ScalarNode && (n.ShortTag() == "!!str" || allowDate && n.ShortTag() == "!!timestamp")
}

// HistoricalID skips notes and malformed headers without treating examples in
// the body as declarations. It does not validate historical workflow fields.
func HistoricalID(raw []byte) string {
	fm, _, err := splitFrontmatter(raw)
	if err != nil {
		return ""
	}
	var fields struct {
		ID yaml.Node `yaml:"id"`
	}
	if yaml.Unmarshal(fm, &fields) != nil {
		return ""
	}
	id, ok := relationString(fields.ID, false)
	if !ok || strings.TrimSpace(id) != id {
		return ""
	}
	return id
}
