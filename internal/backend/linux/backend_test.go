//go:build linux

package linux

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/sys"
)

func uplink() sys.Uplink {
	return sys.Uplink{Gateway: netip.MustParseAddr("192.168.2.1"), Device: "wlp2s0"}
}

func TestApplyValidation(t *testing.T) {
	b := New()
	if err := b.Apply(context.Background(), &cidrs.List{}, uplink()); err == nil {
		t.Fatal("expected error for empty list")
	}
	l, _ := cidrs.Parse([]byte("10.0.0.0/8\n"))
	if err := b.Apply(context.Background(), l, sys.Uplink{}); err == nil {
		t.Fatal("expected error for empty uplink")
	}
}

func TestBuildBatchShape(t *testing.T) {
	l, err := cidrs.Parse([]byte("5.255.255.0/24\n2.56.24.0/22\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := BuildBatch(l, uplink())
	want := "route replace 2.56.24.0/22 via 192.168.2.1 dev wlp2s0 proto 66\n" +
		"route replace 5.255.255.0/24 via 192.168.2.1 dev wlp2s0 proto 66\n"
	if got != want {
		t.Fatalf("batch mismatch:\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildBatchRealList(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "ru_cidrs.txt"))
	if err != nil {
		t.Skipf("no data list: %v", err)
	}
	l, err := cidrs.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	batch := BuildBatch(l, uplink())
	n := strings.Count(batch, "\n")
	if n != len(l.Prefixes) {
		t.Fatalf("lines = %d, prefixes = %d", n, len(l.Prefixes))
	}
	if !strings.Contains(batch, "proto 66") {
		t.Fatal("proto tag missing")
	}
	t.Logf("normalized prefixes: %d, batch size: %d bytes", len(l.Prefixes), len(batch))
}
