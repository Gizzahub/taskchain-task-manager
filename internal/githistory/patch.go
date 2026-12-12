package githistory

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gizzahub/taskchain-task-manager/internal/card"
)

// CE can represent kinds and numbers that this writer cannot round-trip.
// In particular, never recast a feedback ID as an old spelling of a task.
var unsupportedCEID = regexp.MustCompile(`^(FEEDBACK-[0-9]+|(?:TASK|PLAN|BACKLOG|ISSUE)-[0-9]{4,})$`)

var numberedFile = regexp.MustCompile(`^([0-9]+)([a-z]?-.*)$`)

func plannedPath(file, id string) string {
	parts := numberedFile.FindStringSubmatch(path.Base(file))
	if parts == nil {
		return file
	}
	_, number, _ := strings.Cut(id, "-")
	n, err := strconv.ParseUint(number, 10, 64)
	if err != nil || strings.TrimLeft(parts[1], "0") == strconv.FormatUint(n, 10) {
		return file
	}
	return path.Join(path.Dir(file), number+parts[2])
}

var patchPath = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

// renderPatch produces one reversible Git patch, never modifying the checkout.
// Full header context binds every changed card to the reviewed frontmatter.
func (p *Migration) renderPatch(cards []migrationCard) error {
	targets := map[string]map[string][]string{}
	for _, r := range p.References {
		if r.TargetKind == "unresolved" {
			return fmt.Errorf("unresolved %s reference in %s", r.Field, r.Source)
		}
		if targets[r.Source] == nil {
			targets[r.Source] = map[string][]string{}
		}
		targets[r.Source][r.Field] = append(targets[r.Source][r.Field], r.NewTarget)
	}
	occupied := map[string]bool{}
	for _, c := range cards {
		if unsupportedCEID.MatchString(c.id) || unsupportedCEID.MatchString(c.legacy) {
			return fmt.Errorf("%s: ID outside supported migration dialect", c.path)
		}
		occupied[c.path] = true
	}
	var patch strings.Builder
	for i, c := range cards {
		links := targets[c.id]
		if links == nil {
			links = map[string][]string{}
		}
		before, after, err := card.MigrationHeaders(c.raw, p.Identities[i].Planned, links)
		if err != nil {
			return fmt.Errorf("%s: %w", c.path, err)
		}
		nextPath := plannedPath(c.path, p.Identities[i].Planned)
		if nextPath != c.path {
			if occupied[nextPath] {
				return fmt.Errorf("migration path already in use: %s", nextPath)
			}
			occupied[nextPath] = true
			p.Identities[i].PlannedPath = nextPath
		}
		if bytes.Equal(before, after) && nextPath == c.path {
			continue
		}
		if !patchPath.MatchString(c.path) || path.Clean(c.path) != c.path || strings.HasPrefix(c.path, "../") || path.IsAbs(c.path) || !utf8.Valid(before) {
			return fmt.Errorf("unsupported migration path or header: %q", c.path)
		}
		open := c.raw[:bytes.IndexByte(c.raw, '\n')+1]
		rest := c.raw[len(open)+len(before):]
		end := bytes.IndexByte(rest, '\n')
		if end < 0 {
			return fmt.Errorf("%s: closing delimiter needs a newline", c.path)
		}
		fmt.Fprintf(&patch, "diff --git a/%s b/%s\n", c.path, nextPath)
		if nextPath != c.path {
			fmt.Fprintf(&patch, "rename from %s\nrename to %s\n", c.path, nextPath)
		}
		fmt.Fprintf(&patch, "--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n %s", c.path, nextPath, bytes.Count(before, []byte("\n"))+2, bytes.Count(after, []byte("\n"))+2, open)
		for _, part := range []struct {
			sign byte
			data []byte
		}{{'-', before}, {'+', after}} {
			for line := range bytes.SplitAfterSeq(part.data, []byte("\n")) {
				if len(line) > 0 {
					patch.WriteByte(part.sign)
					patch.Write(line)
				}
			}
		}
		patch.WriteByte(' ')
		patch.Write(rest[:end+1])
		if patch.Len() > maxOutput {
			return errors.New("migration patch exceeds 64 MiB")
		}
	}
	p.Patch = patch.String()
	return nil
}
