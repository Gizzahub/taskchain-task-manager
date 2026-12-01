//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package taskflow

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCriterionProcess(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return nil
}
