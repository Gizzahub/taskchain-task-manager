package boardstate

import (
	"fmt"
	"os"
	"path/filepath"
)

// TasksDir is the board root the task noun reads by default. TASKS_DIR
// redirects the whole noun at another corpus directory.
const TasksDir = "tasks"

// ResolveTasksDir reads TASKS_DIR from the environment, defaulting to
// "tasks", and is the one place every task command asks the question, so an
// invalid value is caught once rather than at each call site. An absolute
// override is refused rather than passed through: joining an absolute second
// argument onto the working directory silently names a directory nothing
// populated, and every command would report an empty board instead of the
// misconfiguration.
func ResolveTasksDir() (string, error) {
	tasksDir := os.Getenv("TASKS_DIR")
	if tasksDir == "" {
		return TasksDir, nil
	}
	if filepath.IsAbs(tasksDir) {
		return "", fmt.Errorf("TASKS_DIR must be a directory name relative to the working directory, not an absolute path: %s", tasksDir)
	}
	return tasksDir, nil
}
