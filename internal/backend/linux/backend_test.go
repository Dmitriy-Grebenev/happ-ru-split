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
	return sys.Uplink{
		Gateway:  netip.MustParseAddr("192.168.2.1"),
		Device:   "wlp2s0",
		Gateway6: netip.MustParseAddr("fe80::1"),
		Device6:  "wlp2s0",
	}
}

func TestApplyValidation(t *testing.T) {
	b := New()
	if err := b.Apply(context.Background(), &cidrs.List{}, nil, uplink()); err == nil {
		t.Fatal("expected error for empty list")
	}
	l, _ := cidrs.Parse([]byte("10.0.0.0/8\n"))
	if err := b.Apply(context.Background(), l, nil, sys.Uplink{}); err == nil {
		t.Fatal("expected error for empty uplink")
	}
}

func TestBuildBatch4Shape(t *testing.T) {
	l, err := cidrs.Parse([]byte("5.255.255.0/24\n2.56.24.0/22\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := BuildBatch4(l, uplink())
	want := "route replace 2.56.24.0/22 via 192.168.2.1 dev wlp2s0 proto 66\n" +
		"route replace 5.255.255.0/24 via 192.168.2.1 dev wlp2s0 proto 66\n"
	if got != want {
		t.Fatalf("batch mismatch:\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildBatch6Shape(t *testing.T) {
	l, err := cidrs.Parse6([]byte("2001:db8::/32\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := BuildBatch6(l, uplink())
	want := "route replace 2001:db8::/32 via fe80::1 dev wlp2s0 proto 66\n"
	if got != want {
		t.Fatalf("batch mismatch:\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildBatchRealLists(t *testing.T) {
	data4, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "ru_cidrs.txt"))
	if err != nil {
		t.Skipf("no data list: %v", err)
	}
	l4, err := cidrs.Parse(data4)
	if err != nil {
		t.Fatal(err)
	}
	batch4 := BuildBatch4(l4, uplink())
	if n := strings.Count(batch4, "\n"); n != len(l4.Prefixes) {
		t.Fatalf("v4 lines = %d, prefixes = %d", n, len(l4.Prefixes))
	}
	data6, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "ru_cidrs6.txt"))
	if err != nil {
		t.Skipf("no IPv6 data list: %v", err)
	}
	l6, err := cidrs.Parse6(data6)
	if err != nil {
		t.Fatal(err)
	}
	batch6 := BuildBatch6(l6, uplink())
	if n := strings.Count(batch6, "\n"); n != len(l6.Prefixes) {
		t.Fatalf("v6 lines = %d, prefixes = %d", n, len(l6.Prefixes))
	}
	t.Logf("prefixes: v4=%d v6=%d, batches: %d + %d bytes", len(l4.Prefixes), len(l6.Prefixes), len(batch4), len(batch6))
}
