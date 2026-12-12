package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
	"gopkg.in/yaml.v3"
)

const beadsConversionMaxEntries = 5000
const beadsConversionMaxEdges = 50000

type beadsConversionCard struct {
	ExternalID     string   `json:"externalId"`
	TaskID         string   `json:"taskId"`
	Path           string   `json:"path"`
	Content        string   `json:"content"`
	UnmappedFields []string `json:"unmappedFields"`
}
type beadsConversionBundle struct {
	Version      int                   `json:"version"`
	Kind         string                `json:"kind"`
	SourceSHA256 string                `json:"sourceSha256"`
	SourceBytes  []byte                `json:"sourceBase64"`
	Cards        []beadsConversionCard `json:"cards"`
}
type beadsConvertItem struct {
	id, title, description, status string
	dependencies                   []string
	unmapped                       []string
}

func runBeadsConvert(args []string, out, errOut io.Writer) int {
	f := flag.NewFlagSet("beads-convert", flag.ContinueOnError)
	f.SetOutput(errOut)
	file := f.String("file", "", "Beads JSONL export")
	jsonOut := f.Bool("json", false, "emit JSON conversion bundle")
	if err := f.Parse(args); err != nil {
		return 2
	}
	if *file == "" || *file == "-" || !*jsonOut || f.NArg() != 0 {
		fmt.Fprintln(errOut, "expected beads-convert --file <jsonl> --json")
		return 2
	}
	input, err := os.Open(*file)
	if err != nil {
		fmt.Fprintln(errOut, "beads-convert:", err)
		return 1
	}
	defer input.Close()
	raw, err := io.ReadAll(io.LimitReader(input, beadsInventoryLimit+1))
	if err != nil {
		fmt.Fprintln(errOut, "beads-convert:", err)
		return 1
	}
	if len(raw) > beadsInventoryLimit {
		fmt.Fprintln(errOut, "beads-convert: input exceeds size limit")
		return 1
	}
	bundle, err := convertBeads(raw)
	if err != nil {
		fmt.Fprintln(errOut, "beads-convert:", err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(bundle); err != nil {
		fmt.Fprintln(errOut, "beads-convert:", err)
		return 1
	}
	return 0
}

func convertBeads(raw []byte) (beadsConversionBundle, error) {
	inventory, err := inventoryBeads(bytes.NewReader(raw))
	if err != nil {
		return beadsConversionBundle{}, err
	}
	if len(inventory.Entries) > beadsConversionMaxEntries {
		return beadsConversionBundle{}, fmt.Errorf("too many records")
	}
	items := make([]beadsConvertItem, 0, len(inventory.Entries))
	ids := make(map[string]int, len(inventory.Entries))
	totalEdges := 0
	for _, entry := range inventory.Entries {
		if entry.ExternalID == "" {
			return beadsConversionBundle{}, fmt.Errorf("line %d: missing or invalid ID", entry.Line)
		}
		if _, exists := ids[entry.ExternalID]; exists {
			return beadsConversionBundle{}, fmt.Errorf("line %d: duplicate ID %q", entry.Line, entry.ExternalID)
		}
		var f map[string]json.RawMessage
		if err := json.Unmarshal(entry.Record, &f); err != nil {
			return beadsConversionBundle{}, err
		}
		if _, ok := f["_type"]; ok {
			return beadsConversionBundle{}, fmt.Errorf("line %d: unsupported typed record", entry.Line)
		}
		item := beadsConvertItem{id: entry.ExternalID, unmapped: []string{}}
		if err := requiredBeadsString(f, "title", &item.title); err != nil {
			return beadsConversionBundle{}, fmt.Errorf("line %d: %w", entry.Line, err)
		}
		if strings.TrimSpace(item.title) == "" || strings.ContainsFunc(item.title, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
		}) {
			return beadsConversionBundle{}, fmt.Errorf("line %d: title must be non-empty and single-line without control characters", entry.Line)
		}
		if err := requiredBeadsString(f, "status", &item.status); err != nil {
			return beadsConversionBundle{}, fmt.Errorf("line %d: %w", entry.Line, err)
		}
		if item.status != "open" && item.status != "closed" {
			return beadsConversionBundle{}, fmt.Errorf("line %d: unsupported status %q", entry.Line, item.status)
		}
		if _, ok := f["description"]; ok {
			if err := requiredBeadsString(f, "description", &item.description); err != nil {
				return beadsConversionBundle{}, fmt.Errorf("line %d: %w", entry.Line, err)
			}
		}
		for key := range f {
			if key != "id" && key != "title" && key != "status" && key != "description" && key != "dependencies" {
				item.unmapped = append(item.unmapped, key)
			}
		}
		sort.Strings(item.unmapped)
		if v, ok := f["dependencies"]; ok {
			var deps []map[string]json.RawMessage
			if bytes.Equal(v, []byte("null")) || json.Unmarshal(v, &deps) != nil {
				return beadsConversionBundle{}, fmt.Errorf("line %d: dependencies must be an array", entry.Line)
			}
			seen := map[string]bool{}
			for _, dep := range deps {
				var issue, target, typ string
				if err := requiredBeadsString(dep, "issue_id", &issue); err != nil {
					return beadsConversionBundle{}, fmt.Errorf("line %d: dependency %w", entry.Line, err)
				}
				if err := requiredBeadsString(dep, "depends_on_id", &target); err != nil {
					return beadsConversionBundle{}, fmt.Errorf("line %d: dependency %w", entry.Line, err)
				}
				if err := requiredBeadsString(dep, "type", &typ); err != nil {
					return beadsConversionBundle{}, fmt.Errorf("line %d: dependency %w", entry.Line, err)
				}
				if issue != item.id || target == "" || typ != "blocks" || target == item.id || seen[target] {
					return beadsConversionBundle{}, fmt.Errorf("line %d: unsupported, duplicate or invalid dependency", entry.Line)
				}
				for key := range dep {
					if key != "issue_id" && key != "depends_on_id" && key != "type" {
						item.unmapped = append(item.unmapped, "dependencies."+key)
					}
				}
				seen[target] = true
				item.dependencies = append(item.dependencies, target)
				totalEdges++
				if totalEdges > beadsConversionMaxEdges {
					return beadsConversionBundle{}, fmt.Errorf("too many dependencies")
				}
			}
		}
		sort.Strings(item.unmapped)
		item.unmapped = compactBeadsStrings(item.unmapped)
		ids[item.id] = len(items)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })
	ids = make(map[string]int, len(items))
	for i, item := range items {
		ids[item.id] = i
	}
	state := make([]uint8, len(items))
	var visit func(int) error
	visit = func(i int) error {
		if state[i] == 1 {
			return fmt.Errorf("dependency cycle at %q", items[i].id)
		}
		if state[i] == 2 {
			return nil
		}
		state[i] = 1
		for _, dep := range items[i].dependencies {
			j, ok := ids[dep]
			if !ok {
				return fmt.Errorf("%q references missing dependency %q", items[i].id, dep)
			}
			if err := visit(j); err != nil {
				return err
			}
		}
		state[i] = 2
		return nil
	}
	for i := range items {
		if err := visit(i); err != nil {
			return beadsConversionBundle{}, err
		}
	}
	digest := sha256.Sum256(raw)
	bundle := beadsConversionBundle{Version: 1, Kind: "beads-taskchain-export", SourceSHA256: hex.EncodeToString(digest[:]), SourceBytes: raw, Cards: []beadsConversionCard{}}
	for i, item := range items {
		id := fmt.Sprintf("TASK-%d", i+1)
		zone, status := "todo", "pending"
		if item.status == "closed" {
			zone, status = "done", "done"
		}
		deps := make([]string, 0, len(item.dependencies))
		for _, external := range item.dependencies {
			deps = append(deps, fmt.Sprintf("TASK-%d", ids[external]+1))
		}
		sort.Strings(deps)
		fields := map[string]any{"id": id, "title": item.title, "status": status}
		if len(deps) > 0 {
			fields["depends-on"] = deps
		}
		fm, err := yaml.Marshal(fields)
		if err != nil {
			return beadsConversionBundle{}, err
		}
		content := "---\n" + string(fm) + "---\n\n# " + item.title + "\n"
		if item.description != "" {
			content += "\n" + item.description + "\n"
		}
		path := zone + "/" + id + ".md"
		doc, err := card.Parse([]byte(content))
		if err != nil {
			return beadsConversionBundle{}, fmt.Errorf("render %q: %w", item.id, err)
		}
		view := doc.Snapshot(path)
		if view.ID != id || view.Title != item.title || view.Status != status || !equalBeadsStrings(view.DependsOn, deps) {
			return beadsConversionBundle{}, fmt.Errorf("render %q: card validation mismatch", item.id)
		}
		bundle.Cards = append(bundle.Cards, beadsConversionCard{ExternalID: item.id, TaskID: id, Path: path, Content: content, UnmappedFields: item.unmapped})
	}
	return bundle, nil
}
func requiredBeadsString(fields map[string]json.RawMessage, name string, dest *string) error {
	raw, ok := fields[name]
	if !ok || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dest) != nil {
		return fmt.Errorf("%s must be a string", name)
	}
	return nil
}
func compactBeadsStrings(values []string) []string {
	if len(values) == 0 {
		return values
	}
	out := values[:1]
	for _, v := range values[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}
func equalBeadsStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
