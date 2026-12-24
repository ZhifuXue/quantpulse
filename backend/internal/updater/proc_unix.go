//go:build !windows

package updater

import "os/exec"

func configureSilentCmd(_ *exec.Cmd) {}

func detectSystemHTTPProxy() string { return "" }
