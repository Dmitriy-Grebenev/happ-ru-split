package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/sys"
)

type fakeBackend struct {
	active   bool
	applies  int
	cleanups int
	failNext error
	lastList *cidrs.List
	lastUp   sys.Uplink
}

func (f *fakeBackend) Apply(ctx context.Context, list *cidrs.List, up sys.Uplink) error {
	if f.failNext != nil {
		err := f.failNext
		return err
	}
	f.applies++
	f.active = true
	f.lastList = list
	f.lastUp = up
	return nil
}

func (f *fakeBackend) Cleanup(ctx context.Context) error {
	f.cleanups++
	f.active = false
	return nil
}

func (f *fakeBackend) Status(ctx context.Context) bool { return f.active }

type fakeWorld struct {
	tun  string
	up   sys.Uplink
	list *cidrs.List
	hash string
	err  error
}

func (w *fakeWorld) HappTUN() string { return w.tun }
func (w *fakeWorld) Uplink() (sys.Uplink, error) {
	return w.up, w.err
}
func (w *fakeWorld) List() *cidrs.List { return w.list }
func (w *fakeWorld) ListHash() string  { return w.hash }

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testList(t *testing.T) *cidrs.List {
	t.Helper()
	l, err := cidrs.Parse([]byte("5.255.255.0/24\n2.56.24.0/22\n"))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func newTest(t *testing.T, w *fakeWorld, b *fakeBackend, statePath string) *Engine {
	t.Helper()
	e, err := New(Config{Backend: b, World: w, State: statePath, Log: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func up() sys.Uplink {
	return sys.Uplink{Gateway: netip.MustParseAddr("192.168.2.1"), Device: "wlp2s0"}
}

func TestApplyIdempotent(t *testing.T) {
	l := testList(t)
	w := &fakeWorld{tun: "happ-xray", up: up(), list: l, hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	ctx := context.Background()

	e.Reconcile(ctx)
	if !b.active || b.applies != 1 {
		t.Fatalf("want applied once, got active=%v applies=%d", b.active, b.applies)
	}
	// Second reconcile with identical inputs must not re-apply.
	e.Reconcile(ctx)
	e.Reconcile(ctx)
	if b.applies != 1 {
		t.Fatalf("want no re-apply, applies=%d", b.applies)
	}
}

func TestCleanupWhenTunGoesDown(t *testing.T) {
	l := testList(t)
	w := &fakeWorld{tun: "happ-xray", up: up(), list: l, hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	ctx := context.Background()
	e.Reconcile(ctx)

	w.tun = ""
	e.Reconcile(ctx)
	if b.active || b.cleanups != 1 {
		t.Fatalf("want cleaned up, active=%v cleanups=%d", b.active, b.cleanups)
	}
	// Reconcile again with TUN still down: nothing more to do.
	e.Reconcile(ctx)
	if b.cleanups != 1 {
		t.Fatalf("cleanup should be idempotent, cleanups=%d", b.cleanups)
	}
}

func TestReapplyOnGatewayOrListChange(t *testing.T) {
	l := testList(t)
	w := &fakeWorld{tun: "happ-xray", up: up(), list: l, hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	ctx := context.Background()
	e.Reconcile(ctx)

	w.up = sys.Uplink{Gateway: netip.MustParseAddr("10.0.0.1"), Device: "eth0"}
	e.Reconcile(ctx)
	if b.applies != 2 || b.lastUp.Device != "eth0" {
		t.Fatalf("want re-apply on gateway change, applies=%d up=%+v", b.applies, b.lastUp)
	}

	w.hash = "h2"
	e.Reconcile(ctx)
	if b.applies != 3 {
		t.Fatalf("want re-apply on list change, applies=%d", b.applies)
	}
}

func TestNoTunNoRules(t *testing.T) {
	w := &fakeWorld{list: testList(t), hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	e.Reconcile(context.Background())
	if b.applies != 0 || b.cleanups != 0 {
		t.Fatalf("nothing should happen: applies=%d cleanups=%d", b.applies, b.cleanups)
	}
}

func TestStaleKernelRulesCleanedWhenTunDown(t *testing.T) {
	// A previous daemon crashed leaving rules behind (state says inactive).
	w := &fakeWorld{}
	b := &fakeBackend{active: true}
	e := newTest(t, w, b, "")
	e.Reconcile(context.Background())
	if b.active || b.cleanups != 1 {
		t.Fatalf("stale rules must be removed: active=%v cleanups=%d", b.active, b.cleanups)
	}
}

func TestReapplyWhenKernelRulesDisappear(t *testing.T) {
	w := &fakeWorld{tun: "happ-xray", up: up(), list: testList(t), hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	ctx := context.Background()
	e.Reconcile(ctx)
	b.active = false // someone flushed our table
	e.Reconcile(ctx)
	if b.applies != 2 || !b.active {
		t.Fatalf("want re-apply after kernel flush, applies=%d active=%v", b.applies, b.active)
	}
}

func TestApplyFailureBackoff(t *testing.T) {
	w := &fakeWorld{tun: "happ-xray", up: up(), list: testList(t), hash: "h1"}
	b := &fakeBackend{failNext: errors.New("boom")}
	e := newTest(t, w, b, "")
	ctx := context.Background()
	e.Reconcile(ctx)
	e.Reconcile(ctx) // within backoff window: skipped
	if b.applies != 0 {
		t.Fatalf("applies=%d", b.applies)
	}
	e.retryAfter = time.Now().Add(-time.Second)
	b.failNext = nil
	e.Reconcile(ctx)
	if b.applies != 1 {
		t.Fatalf("want apply after backoff, applies=%d", b.applies)
	}
}

func TestNoUplinkKeepsState(t *testing.T) {
	w := &fakeWorld{tun: "happ-xray", up: up(), list: testList(t), hash: "h1"}
	b := &fakeBackend{}
	e := newTest(t, w, b, "")
	ctx := context.Background()
	e.Reconcile(ctx)

	w.err = errors.New("no route")
	w.tun = "" // TUN flapped, then uplink is unknown
	e.Reconcile(ctx)
	if b.active {
		t.Fatalf("rules should stay? active=%v", b.active)
	}
}
