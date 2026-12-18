//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"

	"example.com/happ-ru-split/internal/backend/windows"
	"example.com/happ-ru-split/internal/daemon"
)

// detectTUN/observe come from the Windows backend once it is implemented.
func runDaemon(ctx context.Context, o daemon.Options) error {
	o.Backend = windows.New()
	return daemon.Run(ctx, o)
}

func platformStatus(ctx context.Context) windows.Status { return windows.StatusOf(ctx) }

func platformCleanup(ctx context.Context) error { return windows.New().Cleanup(ctx) }

func pidAlive(pid int) bool { return false }

func isRoot() bool { return true }

func platformDefaultPaths() (list, list6, state string) {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	dir = filepath.Join(dir, "happ-ru-split")
	return filepath.Join(dir, "ru_cidrs.txt"), filepath.Join(dir, "ru_cidrs6.txt"), filepath.Join(dir, "state.json")
}
