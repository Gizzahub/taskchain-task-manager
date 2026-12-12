package card

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// MigrationFields reads only identity and relation metadata. In particular,
// migrating a legacy card does not require its other fields to be canonical.
func MigrationFields(raw []byte) (string, map[string][]string, error) {
	fm, _, err := splitFrontmatter(raw)
	if err != nil {
		return "", nil, err
	}
	var fields map[string]any
	if err := yaml.Unmarshal(fm, &fields); err != nil {
		return "", nil, err
	}
	id, ok := fields["id"].(string)
	if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id {
		return "", nil, fmt.Errorf("expected a nonempty string id without surrounding spaces")
	}
	links := map[string][]string{}
	for _, key := range []string{"depends-on", "blocks", "blocked-on", "parent", "children", "related"} {
		value := fields[key]
		if value == nil {
			continue
		}
		values, ok := value.([]any)
		if !ok {
			values = []any{value}
		}
		for _, v := range values {
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" || s != strings.TrimSpace(s) {
				return "", nil, fmt.Errorf("invalid %s reference", key)
			}
			links[key] = append(links[key], s)
		}
	}
	return id, links, nil
}
