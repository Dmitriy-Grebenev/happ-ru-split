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
	// Gateway and Device describe the physical IPv4 uplink in use.
	Gateway string
	Device  string
	// Gateway6 and Device6 describe the physical IPv6 uplink (optional).
	Gateway6 string
	Device6  string
	// Prefixes / Prefixes6 are the numbers of normalized RU IPv4/IPv6 prefixes.
	Prefixes  int
	Prefixes6 int
	// ListUpdated is the last CIDR list modification date (DD.MM.YYYY).
	ListUpdated string
	// Error is the last apply error, if any.
	Error string
}

// ErrCancelled is returned when the user dismisses the privilege prompt.
var ErrCancelled = errors.New("authentication cancelled")

// Check is one line of the `doctor` diagnostics.
type Check struct {
	Name   string
	Status string // "OK", "WARN", "FAIL"
	Detail string
}
