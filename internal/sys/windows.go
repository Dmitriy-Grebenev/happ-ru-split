//go:build windows

// Windows helpers. This file was written on Linux and has not been tested on
// a real Windows machine yet; treat it as a starting point (see README).
package sys

import (
	"bufio"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// IsHappInterface reports whether an adapter name looks like Happ's TUN
// adapter. Override with HAPP_RU_SPLIT_IFACE if Happ names it differently.
func IsHappInterface(name string) bool {
	if override := strings.TrimSpace(os.Getenv("HAPP_RU_SPLIT_IFACE")); override != "" {
		return strings.EqualFold(name, override)
	}
	low := strings.ToLower(name)
	if !strings.Contains(low, "happ") {
		return false
	}
	return strings.Contains(low, "tun") || strings.Contains(low, "xray") || strings.Contains(low, "wg")
}

// HappTUN returns the name of the active Happ TUN adapter, or "".
//
// Limitation: unlike the Linux version this does not verify that a Happ core
// process is running; it relies on the adapter name and its up state.
func HappTUN() string {
	if override := strings.TrimSpace(os.Getenv("HAPP_RU_SPLIT_IFACE")); override != "" {
		if iface, err := net.InterfaceByName(override); err == nil && iface.Flags&net.FlagUp != 0 {
			return iface.Name
		}
		return ""
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	found := ""
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !IsHappInterface(iface.Name) {
			continue
		}
		if found == "" || iface.Name < found {
			found = iface.Name
		}
	}
	return found
}

// PhysicalUplink returns the lowest-metric IPv4 default route whose interface
// is not a Happ TUN. Parses `route.exe print -4`; the header is localized on
// non-English Windows, but the active-route rows are numeric so parsing works.
func PhysicalUplink() (Uplink, error) {
	out, err := exec.Command("route.exe", "print", "-4").Output()
	if err != nil {
		return Uplink{}, err
	}
	ifaceNames, err := interfaceNamesByIP()
	if err != nil {
		return Uplink{}, err
	}
	return parseRoutePrint(string(out), ifaceNames)
}

// interfaceNamesByIP maps adapter IPv4 addresses to friendly interface names.
func interfaceNamesByIP() (map[string]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string)
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err != nil || ip.To4() == nil {
				continue
			}
			m[ip.String()] = iface.Name
		}
	}
	return m, nil
}

func parseRoutePrint(out string, ifaceNames map[string]string) (Uplink, error) {
	var best Uplink
	bestMetric := int(^uint(0) >> 1)
	found := false
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 {
			continue
		}
		if f[0] != "0.0.0.0" || f[1] != "0.0.0.0" {
			continue
		}
		gw, err := netip.ParseAddr(f[2])
		if err != nil || !gw.Is4() {
			continue
		}
		metric, err := strconv.Atoi(f[4])
		if err != nil {
			continue
		}
		dev := ifaceNames[f[3]]
		if dev == "" {
			// Unknown mapping (adapter disabled between calls): skip.
			continue
		}
		if IsHappInterface(dev) {
			continue
		}
		if metric < bestMetric {
			best = Uplink{Gateway: gw, Device: dev}
			bestMetric = metric
			found = true
		}
	}
	if !found {
		return Uplink{}, errors.New("no physical IPv4 default route found")
	}
	return best, nil
}
