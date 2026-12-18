// Package sys holds small, dependency-free system helpers shared by backends.
package sys

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Uplink describes the physical default route used to bypass Happ's TUN.
type Uplink struct {
	Gateway  netip.Addr // physical IPv4 default gateway
	Device   string     // physical IPv4 interface
	Gateway6 netip.Addr // physical IPv6 default gateway (optional)
	Device6  string     // physical IPv6 interface (optional)
}

// HappProcs are the process names that run Happ's TUN mode. Xray is the
// default core (it creates a "happ-xray" TUN); sing-box and tun2proxy are
// alternative TUN providers in newer Happ builds. Other tools ship cores with
// the same names (standalone Xray, v2rayN, ...), so a bare process name is not
// enough evidence that the TUN belongs to Happ.
var HappProcs = map[string]bool{
	"xray":          true,
	"sing-box":      true,
	"tun2proxy-bin": true,
}

// HappCoreArgs are argv patterns that identify a core started by Happ's
// vendor directory (instead of an unrelated Xray/sing-box).
var HappCoreArgs = []string{
	"/opt/happ/",
	"/usr/lib/happ/",
	"/usr/share/happ/",
	"/usr/lib/x86_64-linux-gnu/happ/",
	"/usr/lib/aarch64-linux-gnu/happ/",
}

// HappProcessPIDs returns PIDs of running Happ TUN core processes. It only
// counts a process when its executable lives under a Happ vendor directory
// or its comm matches one of the Happ core names AND its cmdline references
// Happ's vendor path. This prevents a standalone Xray/sing-box from being
// mistaken for Happ's TUN.
func HappProcessPIDs() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	// Cache process names so the parent check does not stat /proc repeatedly.
	comms := make(map[int]string)
	commOf := func(pid int) string {
		if v, ok := comms[pid]; ok {
			return v
		}
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
		v := ""
		if err == nil {
			v = strings.TrimSpace(string(b))
		}
		comms[pid] = v
		return v
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if !HappProcs[strings.TrimSpace(commOf(pid))] {
			continue
		}
		if !isHappCore(e.Name(), commOf) {
			continue
		}
		pids = append(pids, pid)
	}
	return pids
}

// isHappCore reports whether /proc/<pid> belongs to a core started by Happ:
// its exe or command line mentions a Happ vendor directory, or its parent is
// Happ's happd daemon.
func isHappCore(pid string, commOf func(int) string) bool {
	base := "/proc/" + pid + "/"
	if exe, err := os.Readlink(base + "exe"); err == nil && hasHappVendorPath(exe) {
		return true
	}
	cmdline, err := os.ReadFile(base + "cmdline")
	if err == nil && hasHappVendorPath(strings.ReplaceAll(string(cmdline), "\x00", " ")) {
		return true
	}
	// Parent process: happd (or the Happ desktop app launching a core).
	ppid := 0
	if stat, err := os.ReadFile(base + "stat"); err == nil {
		// "pid (comm) state ppid ...": comm may contain spaces/parentheses, so
		// parse after the last ')'.
		if i := strings.LastIndexByte(string(stat), ')'); i >= 0 {
			if f := strings.Fields(string(stat[i+1:])); len(f) >= 2 {
				ppid, _ = strconv.Atoi(f[1])
			}
		}
	}
	if ppid > 0 {
		switch commOf(ppid) {
		case "happd", "Happ":
			return true
		}
	}
	return false
}

func hasHappVendorPath(s string) bool {
	for _, p := range HappCoreArgs {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// Hash returns a short hex digest of the CIDR text, for change detection.
func Hash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:8])
}
