//go:build windows

package mcp

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func configureMCPProc(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func terminateMCPProc(pid int) {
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
