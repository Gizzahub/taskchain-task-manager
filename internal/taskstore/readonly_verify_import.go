package taskstore

import (
	"fmt"
	"os"
	"slices"
	"sort"
)

// VerifyIsolatedImportReadOnly checks the native local ID ledger and graph.
// The caller must independently check the filesystem and ensure quiescence.
func VerifyIsolatedImportReadOnly(dir string, expectedIDs []string) error {
	entries, err := ListReadOnly(dir)
	if err != nil {
		return err
	}
	if err := validateGraph(entries); err != nil {
		return fmt.Errorf("dependency graph: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := rejectReadOnlyLock(root, "task board"); err != nil {
		return err
	}
	ledger, err := loadIDs(root)
	if err != nil {
		return fmt.Errorf("ID ledger: %w", err)
	}
	if ledger.SchemaVersion != 2 || ledger.Namespace != "" || ledger.ReservationFloors != nil {
		return fmt.Errorf("expected local version 2 ID ledger")
	}
	ids := append([]string{}, expectedIDs...)
	sort.Strings(ids)
	if !slices.Equal(ledger.Reserved, ids) {
		return fmt.Errorf("ID reservations differ from imported cards")
	}
	actual := make([]string, 0, len(entries))
	for _, entry := range entries {
		actual = append(actual, entry.Card.ID)
	}
	sort.Strings(actual)
	if !slices.Equal(actual, ids) {
		return fmt.Errorf("board identities differ from imported cards")
	}
	return nil
}
