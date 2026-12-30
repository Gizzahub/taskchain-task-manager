package taskflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginKeyGrammarAndStoredValues(t *testing.T) {
	for _, key := range []string{"a", "9", "A._:/@-1", "null", "true", "1e3", strings.Repeat("x", 200)} {
		if err := ValidateOriginKey(key); err != nil {
			t.Errorf("valid key %q: %v", key, err)
		}
	}
	for _, key := range []string{"", "_bad", " x", "x ", "a\nb", "a\"b", "한글", strings.Repeat("x", 201)} {
		if ValidateOriginKey(key) == nil {
			t.Errorf("accepted invalid key %q", key)
		}
	}
	for _, value := range []string{`""`, `" x "`, "null", "true", "1e3", "[a]", "{x: y}"} {
		root := t.TempDir()
		body := "---\nid: TASK-001\norigin-key: " + value + "\n---\n"
		if err := writeFileForTest(root, "tasks/todo/001-probe.md", []byte(body)); err != nil {
			t.Fatal(err)
		}
		results, _, err := ValidateAllIn(t.Context(), root, TasksDir, cardCheck{skipVacuousProbe: true})
		if err != nil || len(results) != 1 {
			t.Fatalf("validation: %v, %v", results, err)
		}
		found := false
		for _, finding := range results[0].Errors {
			if finding.Field == "origin-key" {
				found = true
			}
		}
		if !found {
			t.Errorf("missing origin-key validation for %s", value)
		}
	}
}

func TestOriginKeyReplayPreservesArchivedCardAndLedger(t *testing.T) {
	root := t.TempDir()
	gitInitForTest(t, root)
	if err := os.Mkdir(filepath.Join(root, "tasks"), 0755); err != nil {
		t.Fatal(err)
	}
	opts := NewCardOptions{Root: root, Kind: "task", Title: "First task", OriginKey: "true"}
	first, err := Create(t.Context(), opts)
	if err != nil || first.Existing || !strings.Contains(first.Content, "origin-key: \"true\"\n") {
		t.Fatalf("create: %+v, %v", first, err)
	}
	archived := "tasks/_archive/done/001-first-task.md"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, archived)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, first.Path), filepath.Join(root, archived)); err != nil {
		t.Fatal(err)
	}
	opts.Title = "Other title"
	replayed, err := Create(t.Context(), opts)
	if err != nil || !replayed.Existing || replayed.Path != archived || replayed.ID != first.ID || replayed.Content != first.Content {
		t.Fatalf("replay: %+v, %v", replayed, err)
	}
	opts.Kind = "issue"
	if _, err := Create(t.Context(), opts); !errors.Is(err, ErrNewCardInput) {
		t.Fatalf("kind conflict: %v", err)
	}
	opts.Kind, opts.OriginKey = "task", "True"
	next, err := Create(t.Context(), opts)
	if err != nil || next.ID != "TASK-002" {
		t.Fatalf("replay or conflict consumed an id: %+v, %v", next, err)
	}
}

func TestIntakeRefusesMissingBoardAndSymlinkComponents(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TASKS_DIR", "a/board")
	if _, err := ReadIntakeCards(root); err == nil {
		t.Fatal("missing board accepted")
	}
	if err := os.MkdirAll(filepath.Join(root, "real", "board"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(root, "a")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadIntakeCards(root); err == nil {
		t.Fatal("linked ancestor accepted")
	}
	t.Setenv("TASKS_DIR", "../outside")
	if _, err := ReadIntakeCards(root); err == nil {
		t.Fatal("escaping board accepted")
	}
}

func TestOriginKeyRejectsMalformedMatchingFrontmatterOnly(t *testing.T) {
	root := t.TempDir()
	for _, body := range []string{
		"---\norigin-key: \"a/b\"\ninvalid: [\n---\n",
		"---\norigin-key: a/b\n",
	} {
		if err := writeFileForTest(root, "tasks/todo/001-probe.md", []byte(body)); err != nil {
			t.Fatal(err)
		}
		if _, err := FindOriginKey(root, "a/b"); !errors.Is(err, ErrNewCardInput) {
			t.Fatalf("malformed matching key: %v", err)
		}
		if matches, err := FindOriginKey(root, "a"); err != nil || len(matches) != 0 {
			t.Fatalf("partial match: %v, %v", matches, err)
		}
	}
}

func TestOriginKeySharedFence(t *testing.T) {
	for _, raw := range []string{
		"---\nid: TASK-008\ndescription: |\n  ---\norigin-key: \"a/b\"\n---\n",
		"---\nid: TASK-008\norigin-key: a/b\n---",
		"---\r\nid: TASK-008\r\norigin-key: a/b\r\n---\r\n",
	} {
		root := t.TempDir()
		if err := writeFileForTest(root, "tasks/todo/008-original.md", []byte(raw)); err != nil {
			t.Fatal(err)
		}
		cards, err := FindOriginKey(root, "a/b")
		if err != nil || len(cards) != 1 || cards[0].ID != "TASK-008" || cards[0].Frontmatter["origin-key"] != "a/b" {
			t.Fatalf("lookup %q: %+v, %v", raw, cards, err)
		}
		got, err := Create(t.Context(), NewCardOptions{Root: root, Kind: "task", Title: "Replay", OriginKey: "a/b"})
		if err != nil || !got.Existing || got.ID != "TASK-008" || got.Content != raw {
			t.Fatalf("replay %q: %+v, %v", raw, got, err)
		}
	}
}
