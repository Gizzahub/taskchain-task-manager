package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const beadsInventoryLimit = 64 << 20
const beadsLineLimit = 4 << 20

type beadsInventoryEntry struct {
	Line       int             `json:"line"`
	ExternalID string          `json:"externalId,omitempty"`
	Record     json.RawMessage `json:"record"`
	Findings   []string        `json:"findings"`
}
type beadsInventoryReport struct {
	Version     int                   `json:"version"`
	Kind        string                `json:"kind"`
	ImportReady bool                  `json:"importReady"`
	Entries     []beadsInventoryEntry `json:"entries"`
}

func runBeadsInventory(args []string, out, errOut io.Writer) int {
	f := flag.NewFlagSet("beads-inventory", flag.ContinueOnError)
	f.SetOutput(errOut)
	path := f.String("file", "", "Beads JSONL export")
	jsonOut := f.Bool("json", false, "emit JSON inventory")
	if err := f.Parse(args); err != nil {
		return 2
	}
	if *path == "" || *path == "-" || !*jsonOut || f.NArg() != 0 {
		fmt.Fprintln(errOut, "expected beads-inventory --file <jsonl> --json")
		return 2
	}
	input, err := os.Open(*path)
	if err != nil {
		fmt.Fprintln(errOut, "beads-inventory:", err)
		return 1
	}
	defer input.Close()
	report, err := inventoryBeads(input)
	if err != nil {
		fmt.Fprintln(errOut, "beads-inventory:", err)
		return 1
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		fmt.Fprintln(errOut, "beads-inventory:", err)
		return 1
	}
	return 0
}

func inventoryBeads(input io.Reader) (beadsInventoryReport, error) {
	return inventoryBeadsWithLimit(input, 0)
}

// A zero record limit preserves the unrestricted inventory command behavior.
func inventoryBeadsWithLimit(input io.Reader, maxRecords int) (beadsInventoryReport, error) {
	report := beadsInventoryReport{Version: 1, Kind: "beads-jsonl-inventory", Entries: []beadsInventoryEntry{}}
	data, err := io.ReadAll(io.LimitReader(input, beadsInventoryLimit+1))
	if err != nil {
		return report, err
	}
	if len(data) > beadsInventoryLimit {
		return report, fmt.Errorf("input exceeds %d bytes", beadsInventoryLimit)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	// Include CRLF and the scanner's required spare byte in its buffer cap.
	scanner.Buffer(make([]byte, 4096), beadsLineLimit+3)
	ids := map[string][]int{}
	line := 0
	for scanner.Scan() {
		line++
		if maxRecords > 0 && len(report.Entries) >= maxRecords {
			return report, fmt.Errorf("too many records (limit %d)", maxRecords)
		}
		lineBytes := scanner.Bytes()
		if len(lineBytes) > beadsLineLimit {
			return report, fmt.Errorf("line %d: exceeds %d bytes", line, beadsLineLimit)
		}
		raw := bytes.Trim(lineBytes, " \t\r\n")
		if len(raw) == 0 {
			return report, fmt.Errorf("line %d: empty line", line)
		}
		if !utf8.Valid(raw) {
			return report, fmt.Errorf("line %d: invalid UTF-8", line)
		}
		if err := validateBeadsJSON(raw); err != nil {
			return report, fmt.Errorf("line %d: %w", line, err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return report, fmt.Errorf("line %d: expected JSON object", line)
		}
		entry := beadsInventoryEntry{Line: line, Record: append(json.RawMessage(nil), raw...), Findings: []string{"mapping_required"}}
		if field, ok := fields["id"]; !ok || json.Unmarshal(field, &entry.ExternalID) != nil || strings.TrimSpace(entry.ExternalID) == "" {
			entry.ExternalID = ""
			entry.Findings = append(entry.Findings, "missing_or_invalid_id")
		} else {
			ids[entry.ExternalID] = append(ids[entry.ExternalID], len(report.Entries))
		}
		if _, ok := fields["assignee"]; ok {
			entry.Findings = append(entry.Findings, "assignee_not_claim")
		}
		if _, ok := fields["status"]; ok {
			entry.Findings = append(entry.Findings, "status_mapping_unresolved")
		}
		if _, ok := fields["dependencies"]; ok {
			entry.Findings = append(entry.Findings, "dependency_mapping_unresolved")
		}
		report.Entries = append(report.Entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return report, fmt.Errorf("line %d: %w", line+1, err)
	}
	for _, indexes := range ids {
		if len(indexes) > 1 {
			for _, i := range indexes {
				report.Entries[i].Findings = append(report.Entries[i].Findings, "duplicate_id")
			}
		}
	}
	return report, nil
}

// Reject duplicate object keys at every level; encoding/json alone silently keeps the last.
func validateBeadsJSON(raw []byte) error {
	if !json.Valid(raw) {
		return fmt.Errorf("invalid JSON")
	}
	if err := checkBeadsSurrogates(raw); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := beadsJSONValue(dec, 0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return err
	}
	return nil
}
func beadsJSONValue(dec *json.Decoder, depth int) error {
	if depth > 128 {
		return fmt.Errorf("JSON nesting exceeds 128")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return fmt.Errorf("invalid object key")
			}
			if seen[name] {
				return fmt.Errorf("duplicate object key %q", name)
			}
			seen[name] = true
			if err := beadsJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := beadsJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	default:
		return fmt.Errorf("unexpected delimiter %q", d)
	}
}

// encoding/json replaces unpaired UTF-16 escapes with U+FFFD, which would
// silently change an external ID or merge two distinct object keys.
func checkBeadsSurrogates(raw []byte) error {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' {
			continue
		}
		i++ // JSON syntax was validated above, so an escape has a next byte.
		if raw[i] != 'u' {
			continue
		}
		value, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return fmt.Errorf("invalid unicode escape")
		}
		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return fmt.Errorf("unpaired low surrogate escape")
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
			return fmt.Errorf("unpaired high surrogate escape")
		}
		low, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return fmt.Errorf("unpaired high surrogate escape")
		}
		i += 6
	}
	return nil
}
