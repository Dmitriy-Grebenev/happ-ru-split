// Package engine decides when the split rules should be installed and drives
// a platform backend (nftables on Linux, WFP/routes on Windows, ...).
//
// The engine is deliberately decoupled from the OS: it observes which Happ TUN
// interface (if any) exists, which physical uplink is current, and the CIDR
// list, then calls Backend.Apply/Cleanup only when the desired state differs
// from the applied one.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/state"
	"example.com/happ-ru-split/internal/sys"
)

// Backend is the platform-specific part.
type Backend interface {
	Apply(ctx context.Context, list4, list6 *cidrs.List, up sys.Uplink) error
	Cleanup(ctx context.Context) error
	// Status reports whether the backend's rules are currently present.
	Status(ctx context.Context) bool
}

// World is the observed OS state.
type World interface {
	// HappTUN returns the name of the active Happ TUN interface, or "".
	HappTUN() string
	// Uplink returns the physical default route.
	Uplink() (sys.Uplink, error)
	// List returns the current RU IPv4 prefix list (nil if unavailable).
	List() *cidrs.List
	// ListHash identifies the IPv4 list for change detection.
	ListHash() string
	// List6 returns the current RU IPv6 prefix list (may be nil).
	List6() *cidrs.List
	// ListHash6 identifies the IPv6 list for change detection.
	ListHash6() string
}

// Config wires the engine to a backend and an observable world.
type Config struct {
	Backend Backend
	World   World
	State   string // path to state.json ("" = in-memory only)
	Log     *slog.Logger
}

// Engine owns the applied state.
type Engine struct {
	cfg Config

	mu      sync.Mutex
	applied state.Snapshot
	// retryAfter blocks re-applying after a failure for a short backoff.
	retryAfter time.Time
}

func (e *Engine) lock()   { e.mu.Lock() }
func (e *Engine) unlock() { e.mu.Unlock() }

// New creates an engine and loads the last persisted state.
func New(cfg Config) (*Engine, error) {
	if cfg.Backend == nil || cfg.World == nil {
		return nil, fmt.Errorf("engine: backend and world are required")
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	e := &Engine{cfg: cfg}
	if cfg.State != "" {
		if snap, err := state.Load(cfg.State); err == nil {
			e.applied = *snap
			cfg.Log.Debug("loaded previous state", "active", snap.Active, "gateway", snap.Gateway, "tun", snap.TUN)
		}
	}
	return e, nil
}

// Reconcile converges the kernel state to the desired state.
func (e *Engine) Reconcile(ctx context.Context) {
	e.lock()
	defer e.unlock()
	log := e.cfg.Log

	tun := e.cfg.World.HappTUN()
	if tun == "" {
		if e.applied.Active || e.cfg.Backend.Status(ctx) {
			log.Info("Happ TUN is down, removing split rules")
			if err := e.cfg.Backend.Cleanup(ctx); err != nil {
				log.Error("cleanup failed", "err", err)
				e.save(&state.Snapshot{Error: err.Error()})
				return
			}
			e.save(&state.Snapshot{})
			log.Info("split rules removed")
		}
		return
	}

	list4 := e.cfg.World.List()
	list6 := e.cfg.World.List6()
	if list4 == nil && list6 == nil {
		log.Debug("Happ TUN is up but CIDR list is unavailable")
		return
	}
	up, err := e.cfg.World.Uplink()
	if err != nil {
		// Network churn: leave applied rules alone and retry on next event.
		log.Debug("cannot determine physical uplink", "err", err)
		return
	}

	want := state.Snapshot{
		Active:  true,
		TUN:     tun,
		Gateway: up.Gateway.String(),
		Device:  up.Device,
	}
	if list4 != nil {
		want.Prefixes = len(list4.Prefixes)
		want.ListHash = e.cfg.World.ListHash()
	}
	// IPv6 bypass is applied only when a physical IPv6 default route exists.
	if list6 != nil && len(list6.Prefixes) > 0 && up.Gateway6.IsValid() && up.Device6 != "" {
		want.Prefixes6 = len(list6.Prefixes)
		want.ListHash6 = e.cfg.World.ListHash6()
		want.Gateway6 = up.Gateway6.String()
		want.Device6 = up.Device6
	}
	if e.applied.Active && e.applied.TUN == want.TUN && e.applied.Gateway == want.Gateway &&
		e.applied.Device == want.Device && e.applied.Gateway6 == want.Gateway6 &&
		e.applied.Device6 == want.Device6 && e.applied.ListHash == want.ListHash &&
		e.applied.ListHash6 == want.ListHash6 && e.applied.Prefixes == want.Prefixes &&
		e.applied.Prefixes6 == want.Prefixes6 {
		// Same desired state. Verify the kernel still has it (someone may
		// have flushed routes by hand).
		if e.cfg.Backend.Status(ctx) {
			return
		}
		log.Warn("routes missing in kernel, re-applying")
	}
	if time.Now().Before(e.retryAfter) {
		return
	}

	if err := e.cfg.Backend.Apply(ctx, list4, list6, up); err != nil {
		log.Error("apply failed", "err", err)
		e.retryAfter = time.Now().Add(5 * time.Second)
		// Keep the previous applied state but record the error.
		e.applied.Error = err.Error()
		e.writeState()
		return
	}
	e.retryAfter = time.Time{}
	e.save(&want)
	log.Info("split rules applied", "tun", want.TUN, "gateway", want.Gateway, "device", want.Device,
		"prefixes", want.Prefixes, "prefixes6", want.Prefixes6)
}

func (e *Engine) save(s *state.Snapshot) {
	e.applied = *s
	e.writeState()
}

func (e *Engine) writeState() {
	if e.cfg.State == "" {
		return
	}
	snap := e.applied
	snap.PID = os.Getpid()
	if err := state.Save(e.cfg.State, &snap); err != nil {
		e.cfg.Log.Warn("cannot write state file", "err", err)
	}
}

// Applied returns the last applied snapshot.
func (e *Engine) Applied() state.Snapshot {
	e.lock()
	defer e.unlock()
	return e.applied
}

// LastError returns the last apply error recorded in the state, if any.
func (e *Engine) LastError() error {
	e.lock()
	defer e.unlock()
	if e.applied.Error != "" {
		return fmt.Errorf("%s", e.applied.Error)
	}
	return nil
}

// Cleanup removes rules unconditionally and records the inactive state.
func (e *Engine) Cleanup(ctx context.Context) error {
	e.lock()
	defer e.unlock()
	if err := e.cfg.Backend.Cleanup(ctx); err != nil {
		e.cfg.Log.Error("cleanup failed", "err", err)
		return err
	}
	e.save(&state.Snapshot{})
	return nil
}
