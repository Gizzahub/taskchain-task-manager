//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package taskflow

import (
	"fmt"
	"os/exec"
)

func configureCriterionProcess(_ *exec.Cmd) error {
	return fmt.Errorf("pytest observation requires a worker with Unix process groups")
}
