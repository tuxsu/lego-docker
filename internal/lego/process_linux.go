package lego

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureProcess(command *exec.Cmd) (func() error, func(), error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	killGroup := func() error {
		if command.Process == nil {
			return nil
		}
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	command.Cancel = killGroup
	return command.Start, func() { _ = killGroup() }, nil
}
