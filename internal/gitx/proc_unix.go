//go:build !windows

package gitx

import "os/exec"

func configureCmd(_ *exec.Cmd) {}
