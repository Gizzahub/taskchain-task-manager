package card

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// MigrationHeaders edits only exact scalar spans. Re-encoding the whole YAML
// would lose comments, source spelling, list layout and line endings.
func MigrationHeaders(raw []byte, planned string, links map[string][]string) ([]byte, []byte, error) {
	fm, _, err := splitFrontmatter(raw)
	if err != nil {
		return nil, nil, err
	}
	id, legacy, current, err := MigrationFields(raw)
	if err != nil {
		return nil, nil, err
	}
	if id == planned && reflect.DeepEqual(links, current) {
		return fm, fm, nil
	}
	var fields map[string]yaml.Node
	if err := yaml.Unmarshal(fm, &fields); err != nil {
		return nil, nil, err
	}
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	offsets := []int{0}
	for i, b := range fm {
		if b == '\n' {
			offsets = append(offsets, i+1)
		}
	}
	replace := func(n yaml.Node, to string) error {
		if n.Value == to {
			return nil
		}
		if n.Kind != yaml.ScalarNode || n.Anchor != "" || n.Line < 1 || n.Line >= len(offsets) || n.Column < 1 || strings.ContainsAny(n.Value, "\r\n") {
			return errors.New("unsupported migration scalar")
		}
		line := fm[offsets[n.Line-1]:offsets[n.Line]]
		col := 0
		for c := 1; c < n.Column && col < len(line); c++ {
			_, width := utf8.DecodeRune(line[col:])
			col += width
		}
		token := n.Value
		switch n.Style {
		case yaml.SingleQuotedStyle:
			token = "'" + strings.ReplaceAll(n.Value, "'", "''") + "'"
		case yaml.DoubleQuotedStyle:
			token = `"` + n.Value + `"`
		case 0:
		default:
			return errors.New("unsupported scalar style")
		}
		if !bytes.HasPrefix(line[col:], []byte(token)) {
			return errors.New("cannot locate exact YAML scalar")
		}
		start := offsets[n.Line-1] + col
		edits = append(edits, edit{start, start + len(token), to})
		return nil
	}
	if id != planned {
		if legacy != "" {
			return nil, nil, errors.New("refusing to replace an existing legacy-id")
		}
		if err := replace(fields["id"], planned); err != nil {
			return nil, nil, err
		}
		legacy = id
	}
	for key, list := range current {
		if len(list) != len(links[key]) {
			return nil, nil, fmt.Errorf("%s relation count changed", key)
		}
		n := fields[key]
		values := []*yaml.Node{&n}
		if n.Kind == yaml.SequenceNode {
			values = n.Content
		}
		for i, v := range values {
			if err := replace(*v, links[key][i]); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.start < pos {
			return nil, nil, errors.New("overlapping migration edits")
		}
		out.Write(fm[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.Write(fm[pos:])
	if id != planned {
		newline := "\n"
		if bytes.HasPrefix(raw, []byte("---\r\n")) {
			newline = "\r\n"
		}
		fmt.Fprintf(&out, "legacy-id: '%s'%s", strings.ReplaceAll(id, "'", "''"), newline)
	}
	header := out.Bytes()
	check := append([]byte("---\n"), header...)
	check = append(check, []byte("---\n")...)
	next, old, actual, err := MigrationFields(check)
	if err != nil || next != planned || old != legacy || !reflect.DeepEqual(actual, links) {
		return nil, nil, errors.New("rendered migration differs from plan")
	}
	return fm, header, nil
}
