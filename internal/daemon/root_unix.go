//go:build linux

package daemon

import "os"

func runningAsRoot() bool { return os.Geteuid() == 0 }
