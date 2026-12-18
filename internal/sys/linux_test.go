//go:build linux

package sys

import "testing"

func TestParseProcRoute(t *testing.T) {
	data := []byte(`Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
happ-xray	00000000	00000000	0001	0	0	0	00000000	0	0	0
wlp2s0	00000000	0102A8C0	0003	0	0	600	00000000	0	0	0
eth0	00000000	0100A8C0	0003	0	0	100	00000000	0	0	0
wlp2s0	0002A8C0	00000000	0001	0	0	600	00FFFFFF	0	0	0
`)
	up, err := parseProcRoute(data)
	if err != nil {
		t.Fatal(err)
	}
	if up.Device != "eth0" || up.Gateway.String() != "192.168.0.1" {
		t.Fatalf("got %+v", up)
	}
}

func TestParseProcRouteIgnoresTun(t *testing.T) {
	data := []byte(`Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
happ-xray	00000000	0102A8C0	0003	0	0	0	00000000	0	0	0
`)
	if _, err := parseProcRoute(data); err == nil {
		t.Fatal("expected no-route error when only the Happ TUN has a default route")
	}
}

func TestHexToNetip4(t *testing.T) {
	a, ok := hexToNetip4("0102A8C0")
	if !ok || a.String() != "192.168.2.1" {
		t.Fatalf("got %v %v", a, ok)
	}
}

func TestIsHappInterface(t *testing.T) {
	for _, n := range []string{"happ-xray", "happ-tun", "happ-wg", "happ-tun0"} {
		if !IsHappInterface(n) {
			t.Errorf("%s should be a Happ interface", n)
		}
	}
	for _, n := range []string{"tun0", "utun3", "wg0", "wlp2s0", "happx"} {
		if IsHappInterface(n) {
			t.Errorf("%s should not be a Happ interface", n)
		}
	}
}
