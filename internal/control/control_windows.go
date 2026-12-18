//go:build windows

package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"example.com/happ-ru-split/internal/sys"
)

// Current returns a minimal status on Windows. The service/installer part is
// not implemented yet (see README).
func Current(ctx context.Context) Status {
	return Status{
		HappTUN: sys.HappTUN(),
	}
}

// SetEnabled is not implemented on Windows yet.
func SetEnabled(ctx context.Context, on bool) error {
	return errors.New("enabling/disabling the service on Windows is not implemented yet")
}

// ApplyEnabled is not implemented on Windows yet.
func ApplyEnabled(ctx context.Context, on bool) error {
	return errors.New("enabling/disabling the service on Windows is not implemented yet")
}

// UpdateList is not implemented on Windows yet.
func UpdateList(ctx context.Context) error {
	return errors.New("updating the list through the GUI is not implemented on Windows yet")
}

// DefaultStateFile returns the per-machine state path.
func DefaultStateFile() string {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = `C:\ProgramData`
	}
	return filepath.Join(dir, "happ-ru-split", "state.json")
}

// Doctor is a stub on Windows.
func Doctor(ctx context.Context) []Check {
	return []Check{{Name: "Windows", Status: "WARN", Detail: "doctor is not implemented on Windows yet"}}
}
