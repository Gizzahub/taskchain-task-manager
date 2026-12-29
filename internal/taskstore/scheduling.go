package taskstore

import (
	"fmt"
	"os"
	"slices"
)

// schedulingEntries projects existing file-board references under the board
// lock. A missing task is neither a live blocker nor evidence of completion.
// Never change the source view or relax the adopted archive protocol.
func schedulingEntries(r *os.Root, entries []Entry) ([]Entry, error) {
	present := make(map[string]bool, len(entries))
	for _, entry := range entries {
		present[identityKey(entry.Card.ID)] = true
	}
	var projected []Entry
	for i, entry := range entries {
		var missing map[string]bool
		for j, dep := range entry.Card.DependsOn {
			key := identityKey(dep)
			if present[key] || !isWorkTask(dep) {
				if missing != nil {
					projected[i].Card.DependsOn = append(projected[i].Card.DependsOn, dep)
				}
				continue
			}
			if projected == nil {
				transitions, err := loadTransitionsForStorage(r)
				if err != nil {
					return nil, err
				}
				journal, err := archiveForBoard(r, transitions)
				if err != nil || journal != nil {
					return entries, err
				}
				projected = slices.Clone(entries)
			}
			if missing == nil {
				missing = make(map[string]bool)
				projected[i].Card.DependsOn = append([]string{}, entry.Card.DependsOn[:j]...)
			}
			if missing[key] {
				return nil, fmt.Errorf("duplicate dependency %s in %s", dep, entry.Path)
			}
			missing[key] = true
			projected[i].NonBlockingMissingDependencies = append(projected[i].NonBlockingMissingDependencies, dep)
		}
	}
	if projected == nil {
		return entries, nil
	}
	return projected, nil
}
