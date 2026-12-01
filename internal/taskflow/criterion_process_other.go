//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package taskflow

import (
	"fmt"
	"os"
	"os/exec"
)

func configureCriterionProcess(_ *exec.Cmd) error {
	return fmt.Errorf("pytest observation requires a worker with Unix process groups")
}

func openCriterionReport(_ *os.Root, _ string) (*os.File, error) {
	return nil, fmt.Errorf("pytest report collection requires a Unix worker")
}
