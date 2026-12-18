// Package state persists what the daemon has installed, so status and cleanup
// work without guessing from the kernel.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Snapshot is the last successfully applied state.
type Snapshot struct {
	// Active means the rules are currently installed.
	Active bool `json:"active"`
	// TUN is the Happ TUN interface the rules were applied for.
	TUN string `json:"tun,omitempty"`
	// Gateway / Device describe the physical uplink used in table 100.
	Gateway string `json:"gateway,omitempty"`
	Device  string `json:"device,omitempty"`
	// Prefixes is the number of normalized RU prefixes in the set.
	Prefixes int `json:"prefixes,omitempty"`
	// ListHash identifies the CIDR list that was applied (hex SHA-256).
	ListHash string `json:"listHash,omitempty"`
	// PID of the daemon that owns the state.
	PID int `json:"pid,omitempty"`
	// UpdatedAt is the last change time (Unix seconds).
	UpdatedAt int64 `json:"updatedAt,omitempty"`
	// Error is the last apply error, if any.
	Error string `json:"error,omitempty"`
}

// Path is the default state file location. HAPP_RU_SPLIT_STATE overrides it.
func Path() string {
	if p := os.Getenv("HAPP_RU_SPLIT_STATE"); p != "" {
		return p
	}
	return "/run/happ-ru-split/state.json"
}

// Load returns the current snapshot, or an empty one if none exists.
func Load(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Snapshot{}, nil
		}
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Save atomically writes the snapshot.
func Save(path string, s *Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	s.UpdatedAt = time.Now().Unix()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
