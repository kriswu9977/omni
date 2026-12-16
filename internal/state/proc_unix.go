//go:build !windows

package state

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	time.AfterFunc(250*time.Millisecond, func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	})
}

func buildShellExecCommand(ctx context.Context, mergedPath, javaHome, script string) *exec.Cmd {
	prefix := fmt.Sprintf("export PATH=%q:\"$PATH\"; ", mergedPath)
	if javaHome != "" {
		prefix = fmt.Sprintf("export JAVA_HOME=%q; %s", javaHome, prefix)
	}
	shellBin := "/bin/zsh"
	shellArgs := []string{"-lc", prefix + script}
	if _, err := os.Stat(shellBin); err != nil {
		shellBin = "/bin/sh"
		shellArgs = []string{"-c", prefix + script}
	}
	return exec.CommandContext(ctx, shellBin, shellArgs...)
}
