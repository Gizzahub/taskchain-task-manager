package boardfiles

import "strings"

// These are denied legacy CE state names, not product-owned boardstate
// resources. Recognition grants no migration, cleanup or deletion authority.
func legacyEngineName(name string) bool {
	switch name {
	case ".ce-metrics", ".batch-state.yaml", ".ce-task-cleanup.lock":
		return true
	}
	// boardruntime/cleanup_apply.go creates this quarantine with MkdirTemp.
	const prefix = ".ce-task-cleanup-"
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	suffix := name[len(prefix):]
	if len(suffix) == 0 || len(suffix) > 10 {
		return legacyStagingName(name)
	}
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return legacyStagingName(name)
		}
	}
	return true
}

// legacyStagingName matches the adopted cleanup staging file
// .ce-task-cleanup-<16 hex>-<name>. The name does not end in .md. Recognition
// grants no deletion authority. The digit-only MkdirTemp quarantine stays on
// the matcher above.
func legacyStagingName(name string) bool {
	const prefix = ".ce-task-cleanup-"
	rest := strings.TrimPrefix(name, prefix)
	if rest == name || len(rest) < 18 || rest[16] != '-' {
		return false
	}
	for _, c := range rest[:16] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	base := rest[17:]
	if base == "" || base == "." || base == ".." || strings.Contains(base, "/") || strings.HasSuffix(name, ".md") {
		return false
	}
	return true
}
