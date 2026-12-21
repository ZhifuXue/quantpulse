//go:build windows

package broker

import (
	"os/exec"
	"syscall"
)

func configureBackgroundCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
