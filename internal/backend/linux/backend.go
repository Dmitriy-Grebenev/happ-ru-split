//go:build linux

// Package linux implements the split-tunnel backend for Linux with
// more-specific routes in the main table:
//
//	ip route replace <ru-prefix> via <physical gateway> dev <physical dev> proto 66
//
// Happ's TUN mode (Xray) installs 0.0.0.0/1 + 128.0.0.0/1 via happ-xray; every
// Russian prefix is more specific than those, so the kernel picks the physical
// route during the initial route lookup (including the correct source address).
// Everything else still follows Happ's routes into the tunnel.
//
// Routes are tagged with a private protocol number (66) so cleanup can remove
// exactly what this tool added with one `ip route flush proto 66`.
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

const (
	// RouteProto is the route protocol number used to tag our direct routes.
	RouteProto = 66
)

// Status is the kernel-observed state of our rules.
type Status struct {
	Active  bool
	Gateway string
	Device  string
}

// Backend applies and removes the split-tunnel rules.
type Backend struct{}

// New returns the Linux backend.
func New() *Backend { return &Backend{} }

// Apply installs direct routes for all RU prefixes and removes any leftovers
// from an older version (nftables table, policy rule, table 100). It is
// idempotent: old proto-66 routes are flushed before adding the current list,
// so a changed gateway or prefix list is applied cleanly.
func (b *Backend) Apply(ctx context.Context, list *cidrs.List, up sys.Uplink) error {
	if list == nil || len(list.Prefixes) == 0 {
		return errors.New("empty prefix list")
	}
	if !up.Gateway.IsValid() || up.Device == "" {
		return errors.New("invalid uplink")
	}

	// Remove leftovers from the previous (nftables/policy-routing) design.
	cleanupLegacy(ctx)

	if err := runNftFlushProto(ctx); err != nil {
		return err
	}
	if err := addRoutes(ctx, list, up); err != nil {
		return err
	}
	if !hasRoutes(ctx) {
		return errors.New("routes were not installed")
	}
	return nil
}

// Cleanup removes everything the backend installed. Missing objects are fine.
func (b *Backend) Cleanup(ctx context.Context) error {
	var errs []string
	cleanupLegacy(ctx)
	if out, err := runOut(ctx, "ip", "-4", "route", "flush", "proto", fmt.Sprintf("%d", RouteProto)); err != nil && !isMissing(out) {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return fmt.Errorf("cleanup: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Status reports whether our routes are present. Implements engine.Backend.
func (b *Backend) Status(ctx context.Context) bool { return StatusOf(ctx).Active }

// StatusOf inspects the kernel: any proto-66 route in the main table means
// the split is active. Gateway/device are read from the first such route.
func StatusOf(ctx context.Context) Status {
	var s Status
	out, err := runOut(ctx, "ip", "-4", "route", "show", "proto", fmt.Sprintf("%d", RouteProto))
	if err != nil || strings.TrimSpace(out) == "" {
		return s
	}
	s.Active = true
	first := strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]
	f := strings.Fields(first)
	for i := 0; i < len(f)-1; i++ {
		switch f[i] {
		case "via":
			s.Gateway = f[i+1]
		case "dev":
			s.Device = f[i+1]
		}
	}
	return s
}

// BuildBatch renders the ip -batch input for the given prefixes and uplink.
func BuildBatch(list *cidrs.List, up sys.Uplink) string {
	var b strings.Builder
	gw := up.Gateway.String()
	for _, p := range list.Lines() {
		fmt.Fprintf(&b, "route replace %s via %s dev %s proto %d\n", p, gw, up.Device, RouteProto)
	}
	return b.String()
}

// addRoutes feeds thousands of route commands to ip in one batch process.
func addRoutes(ctx context.Context, list *cidrs.List, up sys.Uplink) error {
	batch := BuildBatch(list, up)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c := exec.CommandContext(cctx, "ip", "-force", "-batch", "-")
	c.Stdin = strings.NewReader(batch)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("ip -batch (%d routes): %v: %s", len(list.Prefixes), err, strings.TrimSpace(stderr.String()+stdout.String()))
	}
	return nil
}

func hasRoutes(ctx context.Context) bool {
	out, err := runOut(ctx, "ip", "-4", "route", "show", "proto", fmt.Sprintf("%d", RouteProto))
	return err == nil && strings.TrimSpace(out) != ""
}

// runNftFlushProto removes our old proto-66 routes.
func runNftFlushProto(ctx context.Context) error {
	if out, err := runOut(ctx, "ip", "-4", "route", "flush", "proto", fmt.Sprintf("%d", RouteProto)); err != nil && !isMissing(out) {
		return fmt.Errorf("flush old routes: %w", err)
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
