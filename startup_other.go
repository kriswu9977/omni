//go:build !windows

package main

import "log"

func initStartupDiagnostics() func() { return func() {} }

func reportFatalError(title, msg string) {
	log.Fatalf("%s: %s", title, msg)
}

func recoverMainPanic() {}
