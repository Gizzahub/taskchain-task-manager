// Package testgit provides helpers for synthetic Git repositories in tests.
package testgit

import (
	"os"
	"testing"
)

// IsolateConfig keeps host-injected Git configuration out of a synthetic
// repository. A test can still inject an override to exercise rejection.
func IsolateConfig(t testing.TB) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "")
	if err := os.Unsetenv("GIT_CONFIG_COUNT"); err != nil {
		t.Fatal(err)
	}
}
