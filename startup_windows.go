//go:build windows

package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"unsafe"
)

var startupLogPath string

func initStartupDiagnostics() func() {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		dir := filepath.Join(home, ".omni")
		_ = os.MkdirAll(dir, 0o755)
		startupLogPath = filepath.Join(dir, "omni-windows.log")
		if f, ferr := os.OpenFile(startupLogPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); ferr == nil {
			log.SetFlags(log.LstdFlags | log.Lmicroseconds)
			log.SetOutput(io.MultiWriter(os.Stderr, f))
			log.Printf("Omni starting on Windows (args=%v)", os.Args)
			return func() { _ = f.Close() }
		}
	}
	return func() {}
}

func reportFatalError(title, msg string) {
	log.Printf("FATAL [%s]: %s", title, msg)
	body := msg
	if startupLogPath != "" {
		body += "\n\n日志文件: " + startupLogPath
	}
	showWindowsMessageBox(title, body)
}

func recoverMainPanic() {
	if r := recover(); r != nil {
		stack := string(debug.Stack())
		reportFatalError("Omni 启动异常", fmt.Sprintf("程序发生未捕获异常: %v\n\n%s", r, stack))
		os.Exit(1)
	}
}

func showWindowsMessageBox(title, body string) {
	u32 := syscall.NewLazyDLL("user32.dll")
	msgBox := u32.NewProc("MessageBoxW")
	tPtr, _ := syscall.UTF16PtrFromString(title)
	bPtr, _ := syscall.UTF16PtrFromString(body)
	const mbIconError = 0x00000010
	_, _, _ = msgBox.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), mbIconError)
}
