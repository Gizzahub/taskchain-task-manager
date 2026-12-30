package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var reportSCPRemote = regexp.MustCompile(`^[^@/:\s]+@([^@/:\s]+):(.+)$`)

func validateReportTracker(route, tracker string) error {
	canonical, ok := canonicalReportTracker(tracker)
	if !ok {
		return errors.New("tracker must be the project's web URL https://<host>/<path>")
	}
	segments := strings.Count(strings.TrimPrefix(canonical, "https://"), "/")
	if route == "github" && segments != 2 {
		return errors.New("github tracker must be https://<host>/owner/repo")
	}
	if route == "gitlab" && segments < 2 {
		return errors.New("gitlab tracker must be https://<host>/group[/subgroup...]/project")
	}
	if canonical != tracker {
		return fmt.Errorf("tracker must be the project's web URL in canonical form; did you mean: tracker: %s", canonical)
	}
	return nil
}

// Generate a hint only for a recognizable project. An SSH port does not
// identify a web port. Preserve valid escapes, but inspect decoded segments.
func canonicalReportTracker(tracker string) (string, bool) {
	raw := strings.TrimSpace(tracker)
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.Contains(raw, `\`) {
		return "", false
	}
	if match := reportSCPRemote.FindStringSubmatch(raw); match != nil {
		raw = "https://" + match[1] + "/" + match[2]
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	host := u.Host
	switch u.Scheme {
	case "https", "http":
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 || port[0] == '0' {
				return "", false
			}
		}
	case "ssh":
		host = u.Hostname()
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	default:
		return "", false
	}
	path := strings.TrimSuffix(strings.TrimRight(u.EscapedPath(), "/"), ".git")
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded == "" || decoded == "." || decoded == ".." ||
			strings.ContainsAny(decoded, `/\`) || strings.IndexFunc(decoded, unicode.IsSpace) >= 0 ||
			strings.IndexFunc(decoded, unicode.IsControl) >= 0 ||
			(i == len(segments)-1 && strings.HasSuffix(decoded, ".git")) {
			return "", false
		}
	}
	return "https://" + host + path, true
}
