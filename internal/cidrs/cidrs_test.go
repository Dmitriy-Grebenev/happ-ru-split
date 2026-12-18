package cidrs

import (
	"net/netip"
	"testing"
)

func TestParseMerges(t *testing.T) {
	l, err := Parse([]byte(`
# comment
1.2.3.0/25
1.2.3.128/25
10.0.0.0/8
10.1.0.0/16
192.168.1.0/24 # trailing
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1.2.3.0/24", "10.0.0.0/8", "192.168.1.0/24"}
	got := l.Lines()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestMergeSimpleSiblings(t *testing.T) {
	// 1.2.3.0/25 + 1.2.3.128/25 => 1.2.3.0/24 (no parent compression below /23)
	l, err := Parse([]byte("1.2.3.0/25\n1.2.3.128/25\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Lines(); len(got) != 1 || got[0] != "1.2.3.0/24" {
		t.Fatalf("got %v", got)
	}
}

func TestContains(t *testing.T) {
	l, err := Parse([]byte("2.56.24.0/22\n5.255.255.0/24\n"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"2.56.24.0":     true,
		"2.56.27.255":   true,
		"2.56.28.0":     false,
		"5.255.255.242": true,
		"5.255.254.1":   false,
		"1.1.1.1":       false,
		"127.0.0.1":     false,
		"":              false,
	}
	for s, want := range cases {
		var ip netip.Addr
		if s != "" {
			ip = netip.MustParseAddr(s)
		}
		if got := l.Contains(ip); got != want {
			t.Errorf("Contains(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{"", "# only comment\n", "not-a-cidr\n", "2001:db8::/32\n"} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%q) should fail", in)
		}
	}
}

func TestParse6(t *testing.T) {
	l, err := Parse6([]byte("2001:db8::/33\n2001:db8:8000::/33\n2a00:1450::/32\n"))
	if err != nil {
		t.Fatal(err)
	}
	// Two /33 siblings merge into 2001:db8::/32.
	want := []string{"2001:db8::/32", "2a00:1450::/32"}
	got := l.Lines()
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if !l.Contains(netip.MustParseAddr("2001:db8:ffff::1")) {
		t.Error("expected 2001:db8:ffff::1 in list")
	}
	if l.Contains(netip.MustParseAddr("2001:db9::1")) {
		t.Error("unexpected match 2001:db9::1")
	}
	if l.Contains(netip.MustParseAddr("1.1.1.1")) {
		t.Error("IPv4 must not match IPv6 list")
	}
	if _, err := Parse6([]byte("1.2.3.0/24\n")); err == nil {
		t.Error("IPv4 in Parse6 must fail")
	}
	if _, err := Parse([]byte("2001:db8::/32\n")); err == nil {
		t.Error("IPv6 in Parse must fail")
	}
}
