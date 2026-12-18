//go:build linux

package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"example.com/happ-ru-split/internal/backend/linux"
	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/state"
	"example.com/happ-ru-split/internal/sys"
)

const serviceName = "happ-ru-split.service"

func defaultStatePath() string {
	if p := os.Getenv("HAPP_RU_SPLIT_STATE"); p != "" {
		return p
	}
	return "/run/happ-ru-split/state.json"
}

func defaultListPath() string {
	if p := os.Getenv("HAPP_RU_SPLIT_LIST"); p != "" {
		return p
	}
	return "/usr/local/share/happ-ru-split/ru_cidrs.txt"
}

// Current collects the status shown by the GUI/CLI.
func Current(ctx context.Context) Status {
	var st Status

	out, _ := exec.CommandContext(ctx, "systemctl", "is-active", serviceName).Output()
	st.ServiceActive = strings.TrimSpace(string(out)) == "active"
	en, _ := exec.CommandContext(ctx, "systemctl", "is-enabled", serviceName).Output()
	enabledState := strings.TrimSpace(string(en))
	st.Enabled = st.ServiceActive || enabledState == "enabled" || enabledState == "enabled-runtime"

	st.HappTUN = sys.HappTUN()

	snap, err := state.Load(defaultStatePath())
	if err != nil {
		snap = &state.Snapshot{}
	}
	if os.Geteuid() == 0 {
		ks := linux.StatusOf(ctx)
		st.RulesActive = ks.Active
		st.Gateway = ks.Gateway
		st.Device = ks.Device
	} else if snap.Active && st.ServiceActive {
		st.RulesActive = true
	}
	if st.RulesActive {
		if st.Gateway == "" {
			st.Gateway = snap.Gateway
		}
		if st.Device == "" {
			st.Device = snap.Device
		}
		st.Prefixes = snap.Prefixes
	}
	if snap.Error != "" && !st.RulesActive {
		st.Error = snap.Error
	}
	if st.Prefixes == 0 {
		st.Prefixes = countPrefixes(defaultListPath())
	}
	return st
}

var (
	countMu      sync.Mutex
	countPath    string
	countModTime time.Time
	countSize    int64
	countValue   int
)

// countPrefixes returns the number of prefixes in the list, cached by mtime.
func countPrefixes(path string) int {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	countMu.Lock()
	defer countMu.Unlock()
	if path == countPath && fi.ModTime().Equal(countModTime) && fi.Size() == countSize {
		return countValue
	}
	l, err := cidrs.Load(path)
	if err != nil {
		return countValue
	}
	countPath, countModTime, countSize, countValue = path, fi.ModTime(), fi.Size(), len(l.Prefixes)
	return countValue
}

// SetEnabled asks for privileges (pkexec) and enables or disables the daemon.
// Call it from a GUI or unprivileged CLI; interactive auth is done by polkit.
func SetEnabled(ctx context.Context, on bool) error {
	if os.Geteuid() == 0 {
		return ApplyEnabled(ctx, on)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// If we are running from the build tree, prefer the installed binary so
	// the polkit policy matches and the action always controls the system.
	if _, err := os.Stat("/usr/local/bin/happ-ru-split"); err == nil && !strings.HasPrefix(exe, "/usr/local/bin/") {
		exe = "/usr/local/bin/happ-ru-split"
	}
	arg := "off"
	if on {
		arg = "on"
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, "pkexec", exe, "set-enabled", arg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && (ee.ExitCode() == 126 || ee.ExitCode() == 127) {
			return ErrCancelled
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// ApplyEnabled performs the privileged action. Must be run as root.
func ApplyEnabled(ctx context.Context, on bool) error {
	action := "disable"
	if on {
		action = "enable"
	}
	out, err := exec.CommandContext(ctx, "systemctl", action, "--now", serviceName).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s %s: %v: %s", action, "--now", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// DefaultStateFile returns the state file path (used by tests/tools).
func DefaultStateFile() string { return filepath.Clean(defaultStatePath()) }
