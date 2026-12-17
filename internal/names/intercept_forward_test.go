package names

import (
	"bytes"
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// lockedTUN is fakeTUN for replies written from other goroutines.
type lockedTUN struct {
	fakeTUN
	mu sync.Mutex
}

func (f *lockedTUN) Write(bufs [][]byte, offset int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fakeTUN.Write(bufs, offset)
}

func (f *lockedTUN) replies() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.written...)
}

// A phone's every lookup goes to the network's DNS address: members' names
// are answered there, the rest forwarded, before the first member list too.
func TestInterceptForward(t *testing.T) {
	client := netip.MustParseAddr("10.77.0.2")
	var mu sync.Mutex
	var asked []string
	forward := func(_ context.Context, q []byte) ([]byte, error) {
		m := parse(t, q)
		mu.Lock()
		asked = append(asked, m.Questions[0].Name.String())
		mu.Unlock()
		// The real server's answer: the query back, as a response.
		r := bytes.Clone(q)
		r[2] |= 0x80
		return r, nil
	}
	member := udpPacket(client, server, 40000, 53, query(t, "office.vpn.", dnsmessage.TypeA, false))
	other := udpPacket(client, server, 40001, 53, query(t, "example.com.", dnsmessage.TypeA, false))
	lookalike := udpPacket(client, server, 40002, 53, query(t, "notvpn.", dnsmessage.TypeA, false))

	for _, tc := range []struct {
		name  string
		table func() *Table
		rcode dnsmessage.RCode // the member's name's answer
	}{
		{"with names", table, dnsmessage.RCodeSuccess},
		{"before the first member list", func() *Table { return nil }, dnsmessage.RCodeServerFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			asked = nil
			mu.Unlock()
			f := &lockedTUN{fakeTUN: fakeTUN{in: [][]byte{member, other, lookalike}}}
			got := readBatch(t, InterceptForward(f, server, tc.table, "vpn", forward), 3)
			for i := range got {
				if len(got[i]) != 0 {
					t.Fatalf("WireGuard got query %d", i)
				}
			}
			deadline := time.Now().Add(5 * time.Second)
			for len(f.replies()) < 3 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			replies := f.replies()
			if len(replies) != 3 {
				t.Fatalf("%d replies, want 3", len(replies))
			}
			ports := map[uint16]dnsmessage.Message{}
			for _, r := range replies {
				src, dst, payload := checkUDP(t, r)
				if src != netip.AddrPortFrom(server, 53) || dst.Addr() != client {
					t.Fatalf("reply from %s to %s", src, dst)
				}
				ports[dst.Port()] = parse(t, payload)
			}
			if m := ports[40000]; m.RCode != tc.rcode {
				t.Fatalf("office.vpn: %v, want %v", m.RCode, tc.rcode)
			}
			for _, p := range []uint16{40001, 40002} {
				if m, ok := ports[p]; !ok || !m.Response {
					t.Fatalf("no forwarded answer on port %d", p)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(asked) != 2 {
				t.Fatalf("forwarded %v, want example.com. and notvpn.", asked)
			}
			for _, a := range asked {
				if a == "office.vpn." {
					t.Fatal("a member's name was forwarded")
				}
			}
		})
	}
}
