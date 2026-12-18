//go:build windows

// Package windows implements the split-tunnel backend for Windows.
//
// THIS CODE WAS WRITTEN ON LINUX AND HAS NOT BEEN TESTED ON WINDOWS (see
// README). It is a working skeleton to build on:
//
//   - DIRECT ROUTES: like the Linux backend it installs more-specific routes
//     for Russian prefixes via the physical gateway (longest-prefix match wins
//     over Happ's default route, and the source address is correct from the
//     first lookup). Routes are added in one batch with a `netsh -f` script and
//     tagged by keeping a list of applied routes in ProgramData.
//
//   - WFP: NOT IMPLEMENTED YET. On Windows Happ's Xray TUN may enable leak
//     protection (autoSystemWfpBlockLeak) which can block traffic that bypasses
//     the TUN. If direct RU traffic is blocked, add WFP permit filters for the
//     RU prefixes, similar to windows/AmneziaRuSplit.psm1 in amnezia-ru-split.
package windows

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/sys"
)

// Status is the kernel-observed state of our rules.
type Status struct {
	Active  bool
	Gateway string
	Device  string
}

// Backend applies and removes the split-tunnel routes.
type Backend struct{}

// New returns the Windows backend.
func New() *Backend { return &Backend{} }

func dataDir() string {
	if d := os.Getenv("ProgramData"); d != "" {
		return filepath.Join(d, "happ-ru-split")
	}
	return `C:\ProgramData\happ-ru-split`
}

func appliedFile() string { return filepath.Join(dataDir(), "applied_routes.txt") }

// Apply installs direct routes for all RU prefixes through the physical
// gateway using a single netsh script.
func (b *Backend) Apply(ctx context.Context, list4, list6 *cidrs.List, up sys.Uplink) error {
	// TODO: IPv6 routes via netsh interface ipv6 once tested on Windows.
	if list4 == nil || len(list4.Prefixes) == 0 {
		return errors.New("empty IPv4 prefix list")
	}
	list := list4
	if !up.Gateway.IsValid() || up.Device == "" {
		return errors.New("invalid uplink")
	}

	// Remove routes from a previous apply (old gateway or old list).
	if err := b.Cleanup(ctx); err != nil {
		return err
	}

	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		return err
	}

	var script strings.Builder
	var applied strings.Builder
	gw := up.Gateway.String()
	ifname := quoteIfName(up.Device)
	for _, p := range list.Lines() {
		fmt.Fprintf(&script, "interface ipv4 add route prefix=%s interface=%s nexthop=%s metric=1 store=active\r\n",
			p, ifname, gw)
		fmt.Fprintf(&applied, "%s\t%s\t%s\n", p, up.Device, gw)
	}

	// Persist the list first so Cleanup can always remove what we attempted.
	if err := os.WriteFile(appliedFile(), []byte(applied.String()), 0o644); err != nil {
		return err
	}
	if err := runNetshScript(ctx, script.String()); err != nil {
		return err
	}

	if !routePresent(ctx, list.Prefixes[0], up) {
		return errors.New("routes were not installed (see logs / run as Administrator)")
	}
	return nil
}

// Cleanup removes all routes recorded in applied_routes.txt. Missing file is
// fine (nothing was applied).
func (b *Backend) Cleanup(ctx context.Context) error {
	data, err := os.ReadFile(appliedFile())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var script strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			continue
		}
		fmt.Fprintf(&script, "interface ipv4 delete route prefix=%s interface=%s nexthop=%s store=active\r\n",
			f[0], quoteIfName(f[1]), f[2])
	}
	var errs []string
	if strings.TrimSpace(script.String()) != "" {
		if err := runNetshScript(ctx, script.String()); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if err := os.Remove(appliedFile()); err != nil && !os.IsNotExist(err) {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return fmt.Errorf("cleanup: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Status reports whether our routes are present. Implements engine.Backend.
func (b *Backend) Status(ctx context.Context) bool { return StatusOf(ctx).Active }

// StatusOf checks whether the first recorded route is present in the kernel
// routing table (`route.exe print -4`).
func StatusOf(ctx context.Context) Status {
	var s Status
	data, err := os.ReadFile(appliedFile())
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return s
	}
	first := strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0]
	f := strings.Split(first, "\t")
	if len(f) != 3 {
		return s
	}
	p, err := netip.ParsePrefix(f[0])
	if err != nil {
		return s
	}
	gw, err := netip.ParseAddr(f[2])
	if err != nil {
		return s
	}
	if !routePresent(ctx, p, sys.Uplink{Gateway: gw, Device: f[1]}) {
		return s
	}
	s.Active = true
	s.Gateway = f[2]
	s.Device = f[1]
	return s
}

// routePresent checks `route.exe print -4` for the destination/mask/gateway
// combination (localized headers do not matter for numeric rows).
func routePresent(ctx context.Context, p netip.Prefix, up sys.Uplink) bool {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "route.exe", "print", "-4").Output()
	if err != nil {
		return false
	}
	netAddr := p.Masked().Addr().String()
	mask := prefixMask(p.Bits())
	text := string(out)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && fields[0] == netAddr && fields[1] == mask && fields[2] == up.Gateway.String() {
			return true
		}
	}
	return false
}

func prefixMask(bits int) string {
	var v uint32
	if bits > 0 {
		v = ^uint32(0) << uint(32-bits)
	}
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}).String()
}

func quoteIfName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `'`) + `"`
}

// runNetshScript writes the commands to a temporary UTF-16-less ASCII file
// and runs `netsh -f <file>`.
func runNetshScript(ctx context.Context, script string) error {
	tmp, err := os.CreateTemp("", "happ-ru-split-*.cmd")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(script); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	c := exec.CommandContext(cctx, "netsh.exe", "-f", tmpName)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("netsh -f: %v: %s", err, strings.TrimSpace(stderr.String()+stdout.String()))
	}
	// netsh often returns 0 even when individual commands failed; the caller
	// verifies that routes actually appeared in the routing table.
	return nil
}
