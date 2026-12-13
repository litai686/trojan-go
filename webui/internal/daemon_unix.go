//go:build !windows

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func DetachSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func ProcessMatches(pid int, expected string) bool {
	if pid <= 0 || expected == "" {
		return false
	}
	actual, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		// /proc is unavailable (for example on macOS); this is only a
		// heuristic. StopDaemon uses the PID returned by the authenticated
		// shutdown endpoint and requires -force before killing an unverified
		// PID, so this must not be treated as proof of identity.
		return true
	}
	actual = strings.TrimSuffix(actual, " (deleted)")
	return filepath.Base(actual) == filepath.Base(expected)
}

func TerminatePID(pid int) error {
	if pid <= 0 {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		return err
	}
	// The management process stops the core before exiting: up to 5s for the
	// core plus up to 5s for the HTTP server. Wait longer than that before
	// resorting to SIGKILL, which would leave the core in its own process
	// group (see ConfigureCommand) behind.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if !ProcessAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return err
	}
	return nil
}
