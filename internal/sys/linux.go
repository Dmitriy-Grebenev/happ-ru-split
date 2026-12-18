//go:build linux

package sys

import (
	"bufio"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Linux paths, overridable in tests.
var (
	LinuxProcNetRoute = "/proc/net/route"
	LinuxProcNetIPv6  = "/proc/net/ipv6_route"
	LinuxSysClassNet  = "/sys/class/net"
)

// PhysicalUplink returns the lowest-metric IPv4 default route on a physical
// device. /proc/net/route is used instead of running `ip`: it is a plain
// read, fast, and works before /usr is mounted (early boot).
func PhysicalUplink() (Uplink, error) {
	data, err := os.ReadFile(LinuxProcNetRoute)
	if err != nil {
		return Uplink{}, err
	}
	up, err := parseProcRoute(data)
	if err != nil {
		return up, err
	}
	// IPv6 is optional: many networks have no physical IPv6 default route.
	if v6, err := os.ReadFile(LinuxProcNetIPv6); err == nil {
		if gw6, dev6, ok := parseProcIPv6Route(v6); ok {
			up.Gateway6, up.Device6 = gw6, dev6
		}
	}
	return up, nil
}

// parseProcIPv6Route extracts the lowest-metric physical IPv6 default route
// from /proc/net/ipv6_route:
//
//	dest(32 hex) plen(2) src(32) plen(2) gateway(32) metric(8) refcnt use flags(8) ifname
func parseProcIPv6Route(data []byte) (netip.Addr, string, bool) {
	var bestGW netip.Addr
	var bestDev string
	bestMetric := int(^uint(0) >> 1)
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		if f[0] != "00000000000000000000000000000000" || !strings.EqualFold(f[1], "00") {
			continue // not a default route
		}
		gw, ok := hexToNetip16(f[4])
		if !ok || gw.IsUnspecified() {
			continue // on-link default without a gateway: not handled
		}
		flags, err := strconv.ParseUint(f[8], 16, 32)
		if err != nil || flags&0x1 == 0 {
			continue // RTF_UP
		}
		dev := f[9]
		if IsHappInterface(dev) || dev == "lo" || dev == "" {
			continue
		}
		metric, err := strconv.ParseUint(f[5], 16, 32)
		if err != nil {
			continue
		}
		if int(metric) < bestMetric {
			bestGW, bestDev, bestMetric = gw, dev, int(metric)
		}
	}
	return bestGW, bestDev, bestDev != ""
}

func hexToNetip16(s string) (netip.Addr, bool) {
	if len(s) != 32 {
		return netip.Addr{}, false
	}
	var b [16]byte
	for i := 0; i < 16; i++ {
		v, err := strconv.ParseUint(s[i*2:i*2+2], 16, 8)
		if err != nil {
			return netip.Addr{}, false
		}
		b[i] = byte(v)
	}
	return netip.AddrFrom16(b), true
}

func parseProcRoute(data []byte) (Uplink, error) {
	var best Uplink
	bestMetric := int(^uint(0) >> 1)
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			first = false // header
			continue
		}
		f := strings.Fields(line)
		// Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT
		if len(f) < 8 {
			continue
		}
		if f[1] != "00000000" || f[7] != "00000000" {
			continue // not a default route
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&0x2 == 0 { // RTF_GATEWAY
			continue
		}
		gw, ok := hexToNetip4(f[2])
		if !ok || gw.IsUnspecified() {
			continue
		}
		dev := f[0]
		if IsHappInterface(dev) {
			continue
		}
		metric, _ := strconv.Atoi(f[6])
		if metric < bestMetric {
			best = Uplink{Gateway: gw, Device: dev}
			bestMetric = metric
		}
	}
	if best.Device == "" {
		return Uplink{}, errNoRoute
	}
	return best, nil
}

type noRouteError struct{}

func (noRouteError) Error() string { return "no physical IPv4 default route found" }

var errNoRoute = noRouteError{}

// hexToNetip4 converts the little-endian hex form used by /proc/net/route.
func hexToNetip4(s string) (netip.Addr, bool) {
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4([4]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}), true
}

// IsHappInterface reports whether name looks like a Happ TUN interface
// (happ-xray, happ-tun, happ-wg, optionally with a suffix). The name can be
// overridden for unusual setups via HAPP_RU_SPLIT_IFACE.
func IsHappInterface(name string) bool {
	if override := strings.TrimSpace(os.Getenv("HAPP_RU_SPLIT_IFACE")); override != "" {
		return name == override || strings.HasPrefix(name, override)
	}
	return strings.HasPrefix(name, "happ-xray") || strings.HasPrefix(name, "happ-tun") || strings.HasPrefix(name, "happ-wg")
}

// HappTUN returns the active Happ TUN interface name, or "".
//
// An interface counts as a Happ TUN when its name matches the known Happ
// names (happ-xray, happ-tun, happ-wg), it is up, and a Happ core process is
// running. The process check matters: a stale interface left behind by a
// crashed core must not make us claim the split is active. The "up" check
// excludes a correctly named interface that a test or another tool created.
func HappTUN() string {
	// Explicit overrides: HAPP_RU_SPLIT_FORCE_TUN wins (used by tests/doctor),
	// then HAPP_RU_SPLIT_IFACE for a custom Happ adapter name.
	if v := strings.TrimSpace(os.Getenv("HAPP_RU_SPLIT_FORCE_TUN")); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("HAPP_RU_SPLIT_IFACE")); v != "" {
		if InterfaceExists(v) {
			return v
		}
		return ""
	}
	if len(HappProcessPIDs()) == 0 {
		return ""
	}
	entries, err := os.ReadDir(LinuxSysClassNet)
	if err != nil {
		return ""
	}
	var found []string
	for _, e := range entries {
		name := e.Name()
		if !IsHappInterface(name) {
			continue
		}
		up, err := os.ReadFile(LinuxSysClassNet + "/" + name + "/operstate")
		if err != nil {
			continue
		}
		if st := strings.TrimSpace(string(up)); st != "up" && st != "unknown" {
			continue
		}
		found = append(found, name)
	}
	if len(found) == 0 {
		return ""
	}
	best := found[0]
	for _, n := range found[1:] {
		if n < best {
			best = n
		}
	}
	return best
}

// SystemHappTUN returns the Happ TUN interface name without the process and
// state checks. Used by tests that create a dummy Happ-like interface.
func SystemHappTUN() string {
	entries, err := os.ReadDir(LinuxSysClassNet)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if IsHappInterface(e.Name()) {
			return e.Name()
		}
	}
	return ""
}

// InterfaceExists reports whether the named network interface exists.
func InterfaceExists(name string) bool {
	iface, err := net.InterfaceByName(name)
	return err == nil && iface != nil
}
