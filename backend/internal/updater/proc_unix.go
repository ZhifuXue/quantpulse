//go:build !windows

package updater

import (
	"os/exec"
	"syscall"
)

func configureSilentCmd(_ *exec.Cmd) {}

func configureDetachedUpdateCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func detectSystemHTTPProxy() string { return "" }
