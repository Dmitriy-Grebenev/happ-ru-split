//go:build linux

package main

import (
	"context"
	"os"
	"syscall"

	"example.com/happ-ru-split/internal/backend/linux"
	"example.com/happ-ru-split/internal/daemon"
)

func runDaemon(ctx context.Context, o daemon.Options) error {
	o.Backend = linux.New()
	return daemon.Run(ctx, o)
}

func platformStatus(ctx context.Context) linux.Status { return linux.StatusOf(ctx) }

func platformCleanup(ctx context.Context) error { return linux.New().Cleanup(ctx) }

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func isRoot() bool { return os.Geteuid() == 0 }

func platformDefaultPaths() (list, list6, state string) {
	return "/usr/share/happ-ru-split/ru_cidrs.txt", "/usr/share/happ-ru-split/ru_cidrs6.txt", "/run/happ-ru-split/state.json"
}
