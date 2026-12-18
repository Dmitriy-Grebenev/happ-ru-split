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
	return "/usr/share/happ-ru-split/ru_cidrs.txt"
}

func defaultList6Path() string {
	if p := os.Getenv("HAPP_RU_SPLIT_LIST6"); p != "" {
		return p
	}
	return "/usr/share/happ-ru-split/ru_cidrs6.txt"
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
		st.Prefixes6 = snap.Prefixes6
		st.Gateway6 = snap.Gateway6
		st.Device6 = snap.Device6
	}
	if snap.Error != "" && !st.RulesActive {
		st.Error = snap.Error
	}
	if st.Prefixes == 0 {
		st.Prefixes = countPrefixes(defaultListPath())
	}
	if st.Prefixes6 == 0 {
		st.Prefixes6 = countPrefixes(defaultList6Path())
	}
	for _, p := range []string{defaultListPath(), defaultList6Path()} {
		if fi, err := os.Stat(p); err == nil {
			d := fi.ModTime().Format("02.01.2006")
			if d > st.ListUpdated {
				st.ListUpdated = d
			}
		}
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
	for _, installed := range []string{"/usr/bin/happ-ru-split", "/usr/local/bin/happ-ru-split"} {
		if _, err := os.Stat(installed); err == nil && exe != installed {
			exe = installed
			break
		}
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

// UpdateList asks for privileges (pkexec) and refreshes the CIDR list.
func UpdateList(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, installed := range []string{"/usr/bin/happ-ru-split", "/usr/local/bin/happ-ru-split"} {
		if _, err := os.Stat(installed); err == nil && exe != installed {
			exe = installed
			break
		}
	}
	args := []string{"update-cidrs", "--list", defaultListPath(), "--list6", defaultList6Path()}
	if os.Geteuid() == 0 {
		out, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("update-cidrs: %v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, "pkexec", append([]string{exe}, args...)...)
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

// Doctor inspects the system and returns diagnostic checks.
func Doctor(ctx context.Context) []Check {
	st := Current(ctx)
	var out []Check
	add := func(name, status, detail string) {
		out = append(out, Check{Name: name, Status: status, Detail: detail})
	}

	// Happ installation and TUN.
	if _, err := os.Stat("/opt/happ/bin/Happ"); err == nil {
		add("Happ", "OK", "installed at /opt/happ")
	} else if _, err := os.Stat("/opt/happ"); err == nil {
		add("Happ", "OK", "/opt/happ found")
	} else {
		add("Happ", "WARN", "not found at /opt/happ (custom path? GUI still works)")
	}
	if st.HappTUN != "" {
		add("Happ TUN", "OK", st.HappTUN)
	} else if len(sys.HappProcessPIDs()) > 0 {
		add("Happ TUN", "WARN", "Happ core is running but no TUN interface was found (Proxy mode?)")
	} else {
		add("Happ TUN", "WARN", "not connected (split works only in TUN mode)")
	}

	// Service.
	svc := "stopped"
	status := "WARN"
	if st.ServiceActive {
		svc = "active"
		status = "OK"
	}
	add("Service", status, "happ-ru-split.service is "+svc)

	// Split routes.
	switch {
	case st.RulesActive:
		add("Split routes", "OK", fmt.Sprintf("%d IPv4 / %d IPv6 prefixes, via %s dev %s", st.Prefixes, st.Prefixes6, st.Gateway, st.Device))
	case !st.Enabled:
		add("Split routes", "WARN", "split is disabled")
	case st.Error != "":
		add("Split routes", "FAIL", shortDetail(st.Error))
	default:
		add("Split routes", "WARN", "enabled, waiting for Happ TUN")
	}

	// Uplinks.
	if up, err := sys.PhysicalUplink(); err != nil {
		add("IPv4 uplink", "FAIL", err.Error())
	} else {
		add("IPv4 uplink", "OK", fmt.Sprintf("via %s dev %s", up.Gateway, up.Device))
		if up.Gateway6.IsValid() {
			add("IPv6 uplink", "OK", fmt.Sprintf("via %s dev %s", up.Gateway6, up.Device6))
		} else {
			add("IPv6 uplink", "WARN", "no physical IPv6 default route (IPv6 bypass inactive)")
		}
	}

	// Lists.
	if l4, err := cidrs.Load(defaultListPath()); err != nil {
		add("IPv4 list", "FAIL", fmt.Sprintf("%s: %v", defaultListPath(), err))
	} else {
		add("IPv4 list", "OK", fmt.Sprintf("%d prefixes in %s", len(l4.Prefixes), defaultListPath()))
	}
	if l6, err := cidrs.Load6(defaultList6Path()); err != nil {
		add("IPv6 list", "WARN", fmt.Sprintf("%s: %v", defaultList6Path(), err))
	} else {
		add("IPv6 list", "OK", fmt.Sprintf("%d prefixes in %s", len(l6.Prefixes), defaultList6Path()))
	}

	// Tools.
	if p, err := exec.LookPath("ip"); err != nil {
		add("Tools", "FAIL", "iproute2 (ip) not found")
	} else {
		add("Tools", "OK", p)
	}
	if _, err := os.Stat("/usr/bin/systemctl"); err != nil {
		if _, err2 := os.Stat("/bin/systemctl"); err2 != nil {
			add("systemd", "FAIL", "systemctl not found")
		}
	}

	// Privileges.
	if os.Geteuid() == 0 {
		add("Privileges", "OK", "root (kernel state verified)")
	} else {
		add("Privileges", "WARN", "not root: kernel check uses state file; run 'sudo happ-ru-split doctor' for full check")
	}
	return out
}

func shortDetail(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}
