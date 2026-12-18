// Package control exposes the state of the split and the enable/disable action
// to the GUI and CLI, without exposing platform details.
package control

import "errors"

// Status is a snapshot of what the GUI shows.
type Status struct {
	// Enabled is the user's persistent choice (service enabled or running).
	Enabled bool
	// ServiceActive means the background daemon is running.
	ServiceActive bool
	// RulesActive means the direct routes are currently installed.
	RulesActive bool
	// HappTUN is the active Happ TUN adapter name, or "".
	HappTUN string
	// Gateway and Device describe the physical uplink in use.
	Gateway string
	Device  string
	// Prefixes is the number of normalized RU prefixes.
	Prefixes int
	// Error is the last apply error, if any.
	Error string
}

// ErrCancelled is returned when the user dismisses the privilege prompt.
var ErrCancelled = errors.New("authentication cancelled")
