package taskstore

// BoardWarning is a writer result that does not undo the card write.
// Path is board-relative and uses slash separators.
type BoardWarning struct {
	Path  string `json:"path"`
	Cause string `json:"cause"`
}
