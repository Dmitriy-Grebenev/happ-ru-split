// Package cidrs loads and normalizes the list of Russian IPv4 prefixes.
package cidrs

import (
	"bufio"
	"bytes"
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strings"
)

// List is a sorted, de-duplicated, merged set of IP prefixes of one family.
type List struct {
	Prefixes []netip.Prefix
}

// Parse reads an IPv4 prefix list, one prefix per line. Blank lines and '#'
// comments are ignored.
func Parse(data []byte) (*List, error) { return parseFamily(data, false) }

// Parse6 reads an IPv6 prefix list.
func Parse6(data []byte) (*List, error) { return parseFamily(data, true) }

func parseFamily(data []byte, v6 bool) (*List, error) {
	seen := make(map[netip.Prefix]struct{}, 8192)
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		// Accept an optional trailing comment ("1.2.3.0/24 # comment").
		if i := strings.IndexAny(text, " \t#"); i >= 0 {
			text = text[:i]
		}
		p, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, fmt.Errorf("line %d: invalid CIDR %q: %w", line, text, err)
		}
		if p.Addr().Is4() == v6 {
			fam := "IPv4"
			if v6 {
				fam = "IPv6"
			}
			return nil, fmt.Errorf("line %d: expected %s prefix, got %q", line, fam, text)
		}
		p = p.Masked()
		// A /0 would swallow everything; skip it defensively.
		if p.Bits() == 0 {
			continue
		}
		seen[p] = struct{}{}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no prefixes found")
	}
	return &List{Prefixes: merge(seen)}, nil
}

// Load reads and parses an IPv4 CIDR list file.
func Load(path string) (*List, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	l, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// Load6 reads and parses an IPv6 CIDR list file.
func Load6(path string) (*List, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	l, err := Parse6(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// merge sorts prefixes and collapses adjacent/overlapping ones using the
// standard prefix-aggregation algorithm (sibling prefixes -> parent).
func merge(seen map[netip.Prefix]struct{}) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if c := out[i].Addr().Compare(out[j].Addr()); c != 0 {
			return c < 0
		}
		return out[i].Bits() < out[j].Bits()
	})

	// Stack-based merge: walk prefixes in sorted order. The top of the stack
	// absorbs the incoming prefix if it contains it, or merges with it if the
	// two are siblings (same prefix length, same parent).
	stack := make([]netip.Prefix, 0, len(out))
	for _, p := range out {
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			if top.Bits() <= p.Bits() && top.Contains(p.Addr()) {
				// p is inside top: drop it.
				p = netip.Prefix{}
				break
			}
			merged, ok := siblingMerge(top, p)
			if !ok {
				break
			}
			stack = stack[:len(stack)-1]
			p = merged
		}
		if p.IsValid() {
			stack = append(stack, p)
		}
	}
	sort.Slice(stack, func(i, j int) bool {
		if c := stack[i].Addr().Compare(stack[j].Addr()); c != 0 {
			return c < 0
		}
		return stack[i].Bits() < stack[j].Bits()
	})
	return stack
}

func siblingMerge(a, b netip.Prefix) (netip.Prefix, bool) {
	if a.Bits() != b.Bits() || a.Bits() == 0 {
		return netip.Prefix{}, false
	}
	parent, err := a.Addr().Prefix(a.Bits() - 1)
	if err != nil {
		return netip.Prefix{}, false
	}
	if !parent.Contains(b.Addr()) {
		return netip.Prefix{}, false
	}
	return parent, true
}

// Contains reports whether ip is in the list.
func (l *List) Contains(ip netip.Addr) bool {
	if l == nil || !ip.IsValid() {
		return false
	}
	if len(l.Prefixes) > 0 && l.Prefixes[0].Addr().Is4() != ip.Is4() {
		return false
	}
	i := sort.Search(len(l.Prefixes), func(i int) bool {
		return lastAddr(l.Prefixes[i]).Compare(ip) >= 0
	})
	if i >= len(l.Prefixes) {
		return false
	}
	return l.Prefixes[i].Contains(ip)
}

// lastAddr returns the highest address in a prefix (IPv4 or IPv6).
func lastAddr(p netip.Prefix) netip.Addr {
	if p.Addr().Is4() {
		a := p.Addr().As4()
		v := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
		hostBits := uint(32 - p.Bits())
		var mask uint32
		if hostBits == 32 {
			mask = ^uint32(0)
		} else if hostBits > 0 {
			mask = (uint32(1) << hostBits) - 1
		}
		v |= mask
		return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
	}
	a16 := p.Addr().As16()
	host := 128 - p.Bits()
	for i := len(a16) - 1; i >= 0 && host > 0; i-- {
		n := host
		if n > 8 {
			n = 8
		}
		a16[i] |= byte((1 << uint(n)) - 1)
		host -= n
	}
	return netip.AddrFrom16(a16)
}

// Lines returns the prefixes in "a.b.c.d/len" form.
func (l *List) Lines() []string {
	out := make([]string, len(l.Prefixes))
	for i, p := range l.Prefixes {
		out[i] = p.String()
	}
	return out
}

// Text renders the list as a plain CIDR-per-line file.
func (l *List) Text() string {
	return strings.Join(l.Lines(), "\n") + "\n"
}

// Stats reports the number of prefixes and the first/last prefix.
func (l *List) Stats() (count int, first, last string) {
	if l == nil || len(l.Prefixes) == 0 {
		return 0, "", ""
	}
	return len(l.Prefixes), l.Prefixes[0].String(), l.Prefixes[len(l.Prefixes)-1].String()
}

// Equal reports whether two lists contain the same prefixes.
func Equal(a, b *List) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Prefixes) != len(b.Prefixes) {
		return false
	}
	for i := range a.Prefixes {
		if a.Prefixes[i] != b.Prefixes[i] {
			return false
		}
	}
	return true
}
