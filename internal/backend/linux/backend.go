//go:build linux

// Package linux implements the split-tunnel backend for Linux with
// more-specific routes in the main table:
//
//	ip -4 route replace <ru-prefix> via <physical gateway> dev <physical dev> proto 66
//	ip -6 route replace <ru-prefix> via <physical gateway6> dev <physical dev> proto 66
//
// Happ's TUN mode (Xray) installs 0.0.0.0/1 + 128.0.0.0/1 (and ::/1 + 8000::/1)
// via happ-xray; every Russian prefix is more specific than those, so the
// kernel picks the physical route during the initial route lookup (including
// the correct source address). Everything else follows Happ's routes into the
// tunnel. IPv6 is applied only when a physical IPv6 default route exists.
//
// Routes are tagged with a private protocol number (66) so cleanup can remove
// exactly what this tool added with `ip route flush proto 66`.
package linux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/sys"
)

// RouteProto is the route protocol number used to tag our direct routes.
const RouteProto = 66

// Status is the kernel-observed state of our rules.
type Status struct {
	Active   bool
	Gateway  string
	Device   string
	Gateway6 string
	Device6  string
}

// Backend applies and removes the split-tunnel rules.
type Backend struct{}

// New returns the Linux backend.
func New() *Backend { return &Backend{} }

// Apply installs direct routes for all RU prefixes (IPv4 and, when a physical
// IPv6 uplink exists, IPv6) and removes any leftovers from an older version
// (nftables table, policy rule, table 100).
func (b *Backend) Apply(ctx context.Context, list4, list6 *cidrs.List, up sys.Uplink) error {
	if (list4 == nil || len(list4.Prefixes) == 0) && (list6 == nil || len(list6.Prefixes) == 0) {
		return errors.New("empty prefix list")
	}

	// Remove leftovers from the previous (nftables/policy-routing) design.
	cleanupLegacy(ctx)

	if err := flushOldRoutes(ctx); err != nil {
		return err
	}

	applied := false
	if list4 != nil && len(list4.Prefixes) > 0 {
		if !up.Gateway.IsValid() || up.Device == "" {
			return errors.New("invalid IPv4 uplink")
		}
		if err := addRoutes(ctx, 4, BuildBatch4(list4, up)); err != nil {
			return err
		}
		applied = applied || hasRoutes(ctx, 4)
	}
	if list6 != nil && len(list6.Prefixes) > 0 && up.Gateway6.IsValid() && up.Device6 != "" {
		if err := addRoutes(ctx, 6, BuildBatch6(list6, up)); err != nil {
			return err
		}
		applied = applied || hasRoutes(ctx, 6)
	}
	if !applied {
		return errors.New("routes were not installed")
	}
	return nil
}

// Cleanup removes everything the backend installed. Missing objects are fine.
func (b *Backend) Cleanup(ctx context.Context) error {
	var errs []string
	cleanupLegacy(ctx)
	for _, family := range []int{4, 6} {
		if out, err := runOut(ctx, "ip", fmt.Sprintf("-%d", family), "route", "flush", "proto", fmt.Sprintf("%d", RouteProto)); err != nil && !isMissing(out) {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("cleanup: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Status reports whether our routes are present. Implements engine.Backend.
func (b *Backend) Status(ctx context.Context) bool { return StatusOf(ctx).Active }

// StatusOf inspects the kernel: any proto-66 route (IPv4 or IPv6) in the main
// table means the split is active.
func StatusOf(ctx context.Context) Status {
	var s Status
	for _, family := range []int{4, 6} {
		out, err := runOut(ctx, "ip", fmt.Sprintf("-%d", family), "route", "show", "proto", fmt.Sprintf("%d", RouteProto))
		if err != nil || strings.TrimSpace(out) == "" {
			continue
		}
		s.Active = true
		first := strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]
		f := strings.Fields(first)
		var gw, dev string
		for i := 0; i < len(f)-1; i++ {
			switch f[i] {
			case "via":
				gw = f[i+1]
			case "dev":
				dev = f[i+1]
			}
		}
		if family == 4 {
			s.Gateway, s.Device = gw, dev
		} else {
			s.Gateway6, s.Device6 = gw, dev
		}
	}
	return s
}

// BuildBatch4 renders the ip -4 -batch input for IPv4 prefixes.
func BuildBatch4(list *cidrs.List, up sys.Uplink) string {
	var b strings.Builder
	gw := up.Gateway.String()
	for _, p := range list.Lines() {
		fmt.Fprintf(&b, "route replace %s via %s dev %s proto %d\n", p, gw, up.Device, RouteProto)
	}
	return b.String()
}

// BuildBatch6 renders the ip -6 -batch input for IPv6 prefixes.
func BuildBatch6(list *cidrs.List, up sys.Uplink) string {
	var b strings.Builder
	gw := up.Gateway6.String()
	for _, p := range list.Lines() {
		fmt.Fprintf(&b, "route replace %s via %s dev %s proto %d\n", p, gw, up.Device6, RouteProto)
	}
	return b.String()
}

func addRoutes(ctx context.Context, family int, batch string) error {
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c := exec.CommandContext(cctx, "ip", fmt.Sprintf("-%d", family), "-force", "-batch", "-")
	c.Stdin = strings.NewReader(batch)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("ip -%d -batch: %v: %s", family, err, strings.TrimSpace(stderr.String()+stdout.String()))
	}
	return nil
}

func hasRoutes(ctx context.Context, family int) bool {
	out, err := runOut(ctx, "ip", fmt.Sprintf("-%d", family), "route", "show", "proto", fmt.Sprintf("%d", RouteProto))
	return err == nil && strings.TrimSpace(out) != ""
}

func flushOldRoutes(ctx context.Context) error {
	for _, family := range []int{4, 6} {
		if out, err := runOut(ctx, "ip", fmt.Sprintf("-%d", family), "route", "flush", "proto", fmt.Sprintf("%d", RouteProto)); err != nil && !isMissing(out) {
			return fmt.Errorf("flush old routes: %w", err)
		}
	}
	return nil
}

// cleanupLegacy removes the nftables table, policy rule and table 100 used by
// earlier development builds. All calls are best-effort.
func cleanupLegacy(ctx context.Context) {
	_, _ = runOut(ctx, "nft", "delete", "table", "ip", "happ_ru_split")
	mark := "0x5255"
	tbl := "100"
	for i := 0; i < 16; i++ {
		if _, err := runOut(ctx, "ip", "-4", "rule", "del", "fwmark", mark, "lookup", tbl); err != nil {
			break
		}
	}
	_, _ = runOut(ctx, "ip", "-4", "route", "flush", "table", tbl)
}

// isMissing reports whether an error output means "the object is not there",
// which makes delete/flush a no-op. Permission errors are never "missing".
func isMissing(out string) bool {
	low := strings.ToLower(out)
	if strings.Contains(low, "operation not permitted") || strings.Contains(low, "permission denied") {
		return false
	}
	return strings.Contains(low, "no such file") || strings.Contains(low, "not found") ||
		strings.Contains(low, "does not exist") || strings.Contains(low, "no such device") ||
		strings.Contains(low, "no such process")
}

func runOut(ctx context.Context, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(cctx, name, args...)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	out := strings.TrimSpace(stdout.String() + stderr.String())
	if err != nil {
		return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, out)
	}
	return out, nil
}
