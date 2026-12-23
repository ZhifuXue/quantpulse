//go:build !windows

package updater

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}
