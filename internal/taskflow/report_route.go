package taskflow

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// ReportRoute describes a declaration only. No tracker client is involved.
type ReportRoute struct {
	Status        string  `json:"status"`
	Route         *string `json:"route"`
	Tracker       *string `json:"tracker"`
	ExternalWrite *string `json:"externalWrite"`
	Writer        *string `json:"writer"`
}

func ReadReportRoute(root string) (ReportRoute, error) {
	var r ReportRoute
	path := filepath.Join(root, "ce-tasks.yaml")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if _, statErr := os.Lstat(path); os.IsNotExist(statErr) {
			return ReportRoute{Status: "undeclared"}, nil
		}
	}
	if err != nil {
		return r, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc map[string]yaml.Node
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return r, fmt.Errorf("ce-tasks.yaml: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return r, errors.New("ce-tasks.yaml must contain one YAML document")
	}
	node, ok := doc["issue-reporting"]
	if !ok {
		return ReportRoute{Status: "undeclared"}, nil
	}
	if node.Kind != yaml.MappingNode {
		return r, errors.New("issue-reporting must be a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Tag != "!!str" {
			return r, errors.New("issue-reporting requires plain field names")
		}
	}
	var fields map[string]yaml.Node
	if err := node.Decode(&fields); err != nil {
		return r, fmt.Errorf("issue-reporting: %w", err)
	}
	for k := range fields {
		switch k {
		case "schema-version", "route", "tracker":
		default:
			return r, fmt.Errorf("unknown issue-reporting field %q", k)
		}
	}
	version := fields["schema-version"]
	if version.Tag != "!!int" || version.Value != "1" {
		return r, errors.New("issue-reporting requires integer schema-version 1")
	}
	route := fields["route"]
	if route.Tag != "!!str" || route.Kind != yaml.ScalarNode {
		return r, errors.New("issue-reporting requires a route string")
	}
	tracker, hasTracker := fields["tracker"]
	r.Status = "declared"
	r.Route = &route.Value
	if hasTracker && route.Value != "github" && route.Value != "gitlab" {
		return r, errors.New("tracker is only valid for github or gitlab")
	}
	switch route.Value {
	case "board":
		writer := "taskchain-task-manager task new issue"
		r.Writer = &writer
	case "none":
	case "github", "gitlab":
		if tracker.Tag != "!!str" || !validTracker(route.Value, tracker.Value) {
			suggestion := strings.TrimSuffix(strings.TrimSuffix(tracker.Value, "/"), ".git")
			if suggestion != tracker.Value && validTracker(route.Value, suggestion) {
				return r, fmt.Errorf("invalid project URL; did you mean: tracker: %s", suggestion)
			}
			return r, errors.New("issue-reporting requires an HTTPS project URL without credentials, query, fragment, trailing slash or .git suffix")
		}
		confirm := "confirm"
		r.Tracker = &tracker.Value
		r.ExternalWrite = &confirm
	default:
		return r, errors.New("invalid issue-reporting route")
	}
	return r, nil
}

func validTracker(route, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, "https://") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	if strings.ContainsAny(u.Path, "\\") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.HasSuffix(u.Path, ".git") {
		return false
	}
	if strings.IndexFunc(u.Path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 2 || (route == "github" && len(parts) != 2) {
		return false
	}
	for _, s := range parts {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	return true
}
