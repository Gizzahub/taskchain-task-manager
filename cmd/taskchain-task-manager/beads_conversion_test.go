package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestBeadsConvertExportAndBlockingDependency(t *testing.T) {
	source := []byte("{\"id\":\"bd-b\",\"title\":\"Follow\",\"status\":\"open\",\"priority\":1,\"issue_type\":\"task\",\"owner\":\"alice\",\"created_at\":\"2026-01-01T00:00:00Z\",\"updated_at\":\"2026-01-01T01:00:00Z\",\"dependencies\":[{\"issue_id\":\"bd-b\",\"depends_on_id\":\"bd-a\",\"type\":\"blocks\",\"created_by\":\"alice\"}]}\n{\"id\":\"bd-a\",\"title\":\"First\",\"status\":\"closed\",\"description\":\"Finished previously\"}\n")
	bundle, err := convertBeads(source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bundle.SourceBytes, source) || len(bundle.Cards) != 2 {
		t.Fatalf("source or card count: %+v", bundle)
	}
	if bundle.Cards[0].ExternalID != "bd-a" || bundle.Cards[0].TaskID != "TASK-1" || bundle.Cards[0].Path != "done/TASK-1.md" {
		t.Fatalf("first: %+v", bundle.Cards[0])
	}
	second := bundle.Cards[1]
	if second.Path != "todo/TASK-2.md" || !strings.Contains(second.Content, "TASK-1") {
		t.Fatalf("second: %+v", second)
	}
	want := []string{"created_at", "dependencies.created_by", "issue_type", "owner", "priority", "updated_at"}
	if !reflect.DeepEqual(second.UnmappedFields, want) {
		t.Fatalf("unmapped=%v", second.UnmappedFields)
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var decoded beadsConversionBundle
	if err := json.Unmarshal(encoded, &decoded); err != nil || !bytes.Equal(decoded.SourceBytes, source) {
		t.Fatalf("backup: %v", err)
	}
}

func TestBeadsConvertDeterministicCardOrder(t *testing.T) {
	a := `{ "id":"bd-a", "title":"A", "status":"open" }`
	b := `{ "id":"bd-b", "title":"B", "status":"closed" }`
	left, err := convertBeads([]byte(a + "\n" + b + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	right, err := convertBeads([]byte(b + "\n" + a + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(left.Cards, right.Cards) {
		t.Fatalf("cards differ: %+v %+v", left.Cards, right.Cards)
	}
	if left.SourceSHA256 == right.SourceSHA256 {
		t.Fatal("distinct source bytes have same hash")
	}
}

func TestBeadsConvertRejectsUnsupportedAndInvalidGraph(t *testing.T) {
	for _, source := range []string{
		`{"_type":"memory","id":"a","title":"A","status":"open"}`,
		`{"id":"a","title":"A","status":"in_progress","assignee":"alice"}`,
		`{"id":"a","title":"A","status":"open","dependencies":[{"issue_id":"a","depends_on_id":"b","type":"related"}]}`,
		`{"id":"a","title":"A","status":"open","dependencies":[{"issue_id":"a","depends_on_id":"b","type":"blocks"}]}`,
		`{"id":"a","title":"A","status":"open","dependencies":[{"issue_id":"a","depends_on_id":"a","type":"blocks"}]}`,
		`{"id":"a","title":"A","status":"open"}` + "\n" + `{"id":"a","title":"B","status":"closed"}`,
		`{"id":"a","title":"A","status":"open","dependencies":[{"issue_id":"a","depends_on_id":"b","type":"blocks"}]}` + "\n" + `{"id":"b","title":"B","status":"open","dependencies":[{"issue_id":"b","depends_on_id":"a","type":"blocks"}]}`,
	} {
		if _, err := convertBeads([]byte(source)); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestBeadsConversionRecordLimitBeforeRetention(t *testing.T) {
	var input strings.Builder
	for i := 0; i < beadsConversionMaxEntries; i++ {
		fmt.Fprintf(&input, "{\"id\":\"bd-%d\",\"title\":\"Task\",\"status\":\"open\"}\n", i)
	}
	data := input.String()
	report, err := inventoryBeadsWithLimit(strings.NewReader(data), beadsConversionMaxEntries)
	if err != nil || len(report.Entries) != beadsConversionMaxEntries {
		t.Fatalf("at limit: %d entries, error %v", len(report.Entries), err)
	}
	input.WriteString("{}\n")
	report, err = inventoryBeadsWithLimit(strings.NewReader(input.String()), beadsConversionMaxEntries)
	if err == nil || !strings.Contains(err.Error(), "too many records") || len(report.Entries) != beadsConversionMaxEntries {
		t.Fatalf("over limit: %d entries, error %v", len(report.Entries), err)
	}
	if _, err := convertBeads([]byte(input.String())); err == nil || !strings.Contains(err.Error(), "too many records") {
		t.Fatalf("conversion should reject over limit: %v", err)
	}
	report, err = inventoryBeads(strings.NewReader(input.String()))
	if err != nil || len(report.Entries) != beadsConversionMaxEntries+1 {
		t.Fatalf("inventory changed: %d entries, error %v", len(report.Entries), err)
	}
}
