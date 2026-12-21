//go:build !windows

package broker

import "os/exec"

func configureBackgroundCmd(_ *exec.Cmd) {}
