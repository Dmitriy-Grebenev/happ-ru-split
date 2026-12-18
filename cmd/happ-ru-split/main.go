// happ-ru-split keeps Russian IPv4 destinations outside Happ's TUN tunnel.
//
//	happ-ru-split run            run the daemon in the foreground (systemd)
//	happ-ru-split status         show current state (text, or --json)
//	happ-ru-split cleanup        remove everything the tool installed
//	happ-ru-split update-cidrs   refresh the RU prefix list from ipverse
//	happ-ru-split version        print version
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/control"
	"example.com/happ-ru-split/internal/daemon"
	"example.com/happ-ru-split/internal/gui"
	"example.com/happ-ru-split/internal/state"
	"example.com/happ-ru-split/internal/sys"
)

// Set by -ldflags "-X main.version=...".
var version = "dev"

const (
	cidrURL  = "https://raw.githubusercontent.com/ipverse/rir-ip/master/country/ru/ipv4-aggregated.txt"
	cidrURL6 = "https://raw.githubusercontent.com/ipverse/rir-ip/master/country/ru/ipv6-aggregated.txt"
)

var defaultListPath, defaultListPath6, defaultStatePath = platformDefaultPaths()

type commonFlags struct {
	list  string
	list6 string
	state string
	debug bool
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.list, "list", envOr("HAPP_RU_SPLIT_LIST", defaultListPath), "path to the RU IPv4 CIDR list")
	fs.StringVar(&c.list6, "list6", envOr("HAPP_RU_SPLIT_LIST6", defaultListPath6), "path to the RU IPv6 CIDR list")
	fs.StringVar(&c.state, "state", envOr("HAPP_RU_SPLIT_STATE", defaultStatePath), "path to the state file")
	fs.BoolVar(&c.debug, "debug", os.Getenv("HAPP_RU_SPLIT_DEBUG") != "", "verbose logging")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage(os.Stderr)
		return 2
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "run":
		return cmdRun(rest)
	case "status":
		return cmdStatus(rest)
	case "cleanup":
		return cmdCleanup(rest)
	case "update-cidrs":
		return cmdUpdateCIDRs(rest)
	case "gui":
		return cmdGUI(rest)
	case "set-enabled":
		return cmdSetEnabled(rest)
	case "doctor":
		return cmdDoctor(rest)
	case "version", "-v", "--version":
		fmt.Println("happ-ru-split", version)
		return 0
	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		usage(os.Stderr)
		return 2
	}
}

func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `happ-ru-split — Russian IPv4 subnets bypass the Happ TUN tunnel

Usage:
  happ-ru-split run [flags]            run the background daemon (root, systemd)
  happ-ru-split status [flags] [--json]
  happ-ru-split cleanup [flags]        remove nftables table, ip rule and route
  happ-ru-split update-cidrs [--list PATH] [--url URL]
  happ-ru-split gui                     open the graphical window
  happ-ru-split set-enabled on|off      enable/disable the daemon (root)
  happ-ru-split doctor                  diagnose the setup
  happ-ru-split version

Flags:
  --list PATH    RU IPv4 CIDR list (default `+defaultListPath+`)
  --list6 PATH   RU IPv6 CIDR list (default `+defaultListPath6+`)
  --state PATH   state file (default `+defaultStatePath+`)
  --debug        verbose logging
`)
}

func newLogger(debug bool) *slog.Logger {
	lvl := slog.LevelInfo
	if debug {
		lvl = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	var cf commonFlags
	cf.register(fs)
	poll := fs.Duration("poll", 30*time.Second, "safety-net reconcile interval")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	log := newLogger(cf.debug)
	log.Info("starting happ-ru-split", "version", version, "list", cf.list)
	err := runDaemon(context.Background(), daemon.Options{
		ListPath:     cf.list,
		ListPath6:    cf.list6,
		StatePath:    cf.state,
		Log:          log,
		PollInterval: *poll,
	})
	if err != nil {
		log.Error("fatal", "err", err)
		return 1
	}
	return 0
}

type statusOutput struct {
	DaemonRunning bool   `json:"daemonRunning"`
	HappTUN       string `json:"happTun"`
	RulesActive   bool   `json:"rulesActive"`
	Gateway       string `json:"gateway,omitempty"`
	Device        string `json:"device,omitempty"`
	Prefixes      int    `json:"prefixes"`
	Prefixes6     int    `json:"prefixes6,omitempty"`
	ListHash      string `json:"listHash,omitempty"`
	StateFile     string `json:"stateFile"`
	Error         string `json:"error,omitempty"`
}

func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	var cf commonFlags
	cf.register(fs)
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	out := buildStatus(context.Background(), cf)
	if *asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(out)
	} else {
		fmt.Println(formatStatus(out))
	}
	if !out.RulesActive {
		return 3
	}
	return 0
}

func buildStatus(ctx context.Context, cf commonFlags) statusOutput {
	out := statusOutput{StateFile: cf.state, HappTUN: sys.HappTUN()}
	snap, snapErr := state.Load(cf.state)
	if snapErr == nil {
		out.DaemonRunning = pidAlive(snap.PID)
	}
	// Inspecting nftables/ip rules requires root. For unprivileged users fall
	// back to the state file written by the daemon; root gets ground truth
	// from the kernel.
	if isRoot() {
		ks := platformStatus(ctx)
		out.RulesActive = ks.Active
		out.Gateway = ks.Gateway
		out.Device = ks.Device
	} else if snapErr == nil {
		out.RulesActive = snap.Active
		if snap.Active {
			out.Gateway = snap.Gateway
			out.Device = snap.Device
		}
	}
	if snapErr == nil {
		if out.RulesActive {
			out.Prefixes = snap.Prefixes
			out.Prefixes6 = snap.Prefixes6
			out.ListHash = snap.ListHash
		}
		if snap.Error != "" && !out.RulesActive {
			out.Error = snap.Error
		}
	}
	if out.RulesActive && out.Prefixes == 0 {
		// Rules exist but state is unknown (installed by an older run).
		if l, err := cidrs.Load(cf.list); err == nil {
			out.Prefixes = len(l.Prefixes)
		}
	}
	return out
}

func formatStatus(s statusOutput) string {
	var b strings.Builder
	yn := func(v bool) string {
		if v {
			return "yes"
		}
		return "no"
	}
	fmt.Fprintf(&b, "Daemon running : %s\n", yn(s.DaemonRunning))
	if s.HappTUN != "" {
		fmt.Fprintf(&b, "Happ TUN       : %s\n", s.HappTUN)
	} else {
		fmt.Fprintf(&b, "Happ TUN       : not connected\n")
	}
	fmt.Fprintf(&b, "Split rules    : %s\n", yn(s.RulesActive))
	if s.RulesActive {
		fmt.Fprintf(&b, "Uplink         : via %s dev %s\n", s.Gateway, s.Device)
		if s.Prefixes6 > 0 {
			fmt.Fprintf(&b, "RU prefixes    : %d IPv4 + %d IPv6\n", s.Prefixes, s.Prefixes6)
		} else {
			fmt.Fprintf(&b, "RU prefixes    : %d\n", s.Prefixes)
		}
	}
	if s.Error != "" {
		fmt.Fprintf(&b, "Last error     : %s\n", s.Error)
	}
	return strings.TrimRight(b.String(), "\n")
}

func cmdCleanup(args []string) int {
	fs := flag.NewFlagSet("cleanup", flag.ContinueOnError)
	var cf commonFlags
	cf.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	log := newLogger(cf.debug)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := platformCleanup(ctx); err != nil {
		log.Error("cleanup failed", "err", err)
		return 1
	}
	// A running daemon notices the missing chain on its next safety-net tick
	// and re-applies while Happ is connected; that is expected. Stop the
	// service first if the split should stay off.
	if snap, err := state.Load(cf.state); err == nil && pidAlive(snap.PID) {
		fmt.Fprintln(os.Stderr, "note: the daemon is still running; it will re-apply the rules while Happ is connected")
	}
	_ = state.Save(cf.state, &state.Snapshot{})
	fmt.Println("split rules removed")
	return 0
}

func cmdGUI(args []string) int {
	fs := flag.NewFlagSet("gui", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := gui.Run(version); err != nil {
		fmt.Fprintln(os.Stderr, "gui:", err)
		return 1
	}
	return 0
}

func cmdSetEnabled(args []string) int {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		fmt.Fprintln(os.Stderr, "usage: happ-ru-split set-enabled on|off")
		return 2
	}
	on := args[0] == "on"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := control.ApplyEnabled(ctx, on); err != nil {
		fmt.Fprintln(os.Stderr, "set-enabled:", err)
		return 1
	}
	if on {
		fmt.Println("split enabled")
	} else {
		fmt.Println("split disabled")
	}
	return 0
}

func cmdUpdateCIDRs(args []string) int {
	fs := flag.NewFlagSet("update-cidrs", flag.ContinueOnError)
	list := fs.String("list", envOr("HAPP_RU_SPLIT_LIST", defaultListPath), "destination IPv4 CIDR file")
	list6 := fs.String("list6", envOr("HAPP_RU_SPLIT_LIST6", defaultListPath6), "destination IPv6 CIDR file")
	url := fs.String("url", cidrURL, "IPv4 source URL")
	url6 := fs.String("url6", cidrURL6, "IPv6 source URL")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := updateCIDRs(*url, *list, false); err != nil {
		fmt.Fprintln(os.Stderr, "update-cidrs (IPv4):", err)
		return 1
	}
	if err := updateCIDRs(*url6, *list6, true); err != nil {
		fmt.Fprintln(os.Stderr, "update-cidrs (IPv6):", err)
		return 1
	}
	return 0
}

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	var cf commonFlags
	cf.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	checks := control.Doctor(ctx)
	failed := false
	for _, c := range checks {
		fmt.Printf("[%-4s] %-24s %s\n", c.Status, c.Name, c.Detail)
		if c.Status == "FAIL" {
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

func updateCIDRs(url, dest string, v6 bool) error {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var list *cidrs.List
	if v6 {
		list, err = cidrs.Parse6(body)
	} else {
		list, err = cidrs.Parse(body)
	}
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	minCount := 1000
	if v6 {
		minCount = 500
	}
	if len(list.Prefixes) < minCount {
		return fmt.Errorf("suspiciously small list: %d prefixes", len(list.Prefixes))
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, []byte(list.Text()), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	n, first, last := list.Stats()
	fmt.Printf("Updated %s: %d prefixes (%s … %s)\n", dest, n, first, last)
	return nil
}
