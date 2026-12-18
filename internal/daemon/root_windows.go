//go:build windows

package daemon

// TODO: check for an elevated token (GetCurrentProcessToken + TokenElevation).
func runningAsRoot() bool { return true }
