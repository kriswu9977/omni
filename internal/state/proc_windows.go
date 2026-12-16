//go:build windows

package state

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func terminateProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := kill.Run(); err != nil {
		if p, perr := os.FindProcess(pid); perr == nil && p != nil {
			_ = p.Kill()
		}
	}
}

func buildShellExecCommand(ctx context.Context, _, _, script string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd.exe", "/C", script)
}
