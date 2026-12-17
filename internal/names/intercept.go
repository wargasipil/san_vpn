package names

import (
	"context"
	"encoding/binary"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/tun"
)

// Intercept wraps the tunnel WireGuard reads from. A DNS query over UDP to
// server (wire.DNSAddr of the network) never reaches WireGuard: it is
// answered on the spot and the reply written back into the tunnel, as if it
// had come from a name server at that address. Everything else passes through
// untouched. Nothing listens on port 53, so this cannot clash with a DNS
// server the machine already runs.
//
// table gives the current names: nil until the first member list, when
// queries fail for the moment. If the table says a member holds server, its
// traffic passes through too.
func Intercept(dev tun.Device, server netip.Addr, table func() *Table) tun.Device {
	return &interceptor{Device: dev, server: server, table: table}
}

// Forward asks a real name server one query and returns its answer.
type Forward func(ctx context.Context, query []byte) ([]byte, error)

// forwardTimeout bounds one forwarded query; resolvers retry on their own.
const forwardTimeout = 5 * time.Second

// maxForwards is how many forwarded queries may wait at once; past it new
// ones are dropped, and the resolver asks again.
const maxForwards = 64

// InterceptForward is Intercept for a machine whose every lookup goes to
// server, as on Android, where a VPN app names one DNS server for all names:
// the members' names are answered as Intercept does, and a query for any
// other name is sent to forward, its answer written back the same way.
// domain is the members' domain until the first member list names it; until
// then names in it fail for the moment and the rest are still forwarded, so
// the phone keeps its internet while the relay is out of reach.
func InterceptForward(dev tun.Device, server netip.Addr, table func() *Table, domain string, forward Forward) tun.Device {
	return &interceptor{Device: dev, server: server, table: table, domain: domain, forward: forward, slots: make(chan struct{}, maxForwards)}
}

type interceptor struct {
	tun.Device
	server netip.Addr
	table  func() *Table

	// Set by InterceptForward only.
	domain  string
	forward Forward
	slots   chan struct{}
}

func (d *interceptor) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, err := d.Device.Read(bufs, sizes, offset)
	t := d.table()
	if t != nil && t.Server != d.server {
		return n, err
	}
	for i := range n {
		if sizes[i] < 1 {
			continue
		}
		pkt := bufs[i][offset : offset+sizes[i]]
		if d.forward != nil {
			client, sport, q, caught := udpQuery(d.server, pkt)
			if caught && q != nil && outside(t, d.domain, q) {
				sizes[i] = 0
				d.forwardQuery(client, sport, q, offset)
				continue
			}
		}
		reply, caught := answerPacket(t, d.server, pkt)
		if !caught {
			continue
		}
		// Taken out of the batch: WireGuard skips empty slots.
		sizes[i] = 0
		if reply == nil {
			continue
		}
		d.writeBack(reply, offset)
	}
	return n, err
}

// writeBack puts a reply packet into the tunnel, towards the operating system.
func (d *interceptor) writeBack(reply []byte, offset int) {
	buf := make([]byte, offset+len(reply))
	copy(buf[offset:], reply)
	_, _ = d.Device.Write([][]byte{buf}, offset)
}

// forwardQuery sends one query to the real name server in the background
// and writes its answer back. The read loop never waits on the network.
func (d *interceptor) forwardQuery(client netip.Addr, sport uint16, query []byte, offset int) {
	select {
	case d.slots <- struct{}{}:
	default:
		return // too many waiting; the resolver will ask again
	}
	query = append([]byte(nil), query...)
	go func() {
		defer func() { <-d.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), forwardTimeout)
		defer cancel()
		resp, err := d.forward(ctx, query)
		if err != nil || len(resp) == 0 || len(resp) > 65507 {
			return
		}
		d.writeBack(udpPacket(d.server, client, 53, sport, resp), offset)
	}()
}

// outside says whether query asks for a name outside the members' domain:
// t's, or domain before the first member list. A query too broken to read
// is not outside: Answer drops it.
func outside(t *Table, domain string, query []byte) bool {
	if t != nil {
		domain = t.Domain
	}
	var p dnsmessage.Parser
	h, err := p.Start(query)
	if err != nil || h.Response {
		return false
	}
	q, err := p.Question()
	if err != nil {
		return false
	}
	name := strings.TrimSuffix(strings.ToLower(q.Name.String()), ".")
	return domain == "" || (name != domain && !strings.HasSuffix(name, "."+domain))
}

// answerPacket handles one IPv4 packet leaving the operating system. caught
// says it was a DNS query to server, which WireGuard must not see; reply is
// the packet to send back, nil for a query that gets none.
func answerPacket(t *Table, server netip.Addr, pkt []byte) (reply []byte, caught bool) {
	client, sport, query, caught := udpQuery(server, pkt)
	if !caught || query == nil {
		return nil, caught
	}
	resp := Answer(t, query)
	if resp == nil {
		return nil, true
	}
	return udpPacket(server, client, 53, sport, resp), true
}

// udpQuery picks a DNS query to server out of one IPv4 packet. caught says
// the packet is one, which WireGuard must not see; query is nil for one too
// broken to answer.
func udpQuery(server netip.Addr, pkt []byte) (client netip.Addr, sport uint16, query []byte, caught bool) {
	if !server.IsValid() || len(pkt) < 20 || pkt[0]>>4 != 4 {
		return client, 0, nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	total := int(binary.BigEndian.Uint16(pkt[2:4]))
	if ihl < 20 || total < ihl+8 || total > len(pkt) || pkt[9] != 17 {
		return client, 0, nil, false
	}
	if netip.AddrFrom4([4]byte(pkt[16:20])) != server {
		return client, 0, nil, false
	}
	udp := pkt[ihl:total]
	if binary.BigEndian.Uint16(udp[2:4]) != 53 {
		return client, 0, nil, false
	}
	// A fragment, or a datagram that does not fit its packet: a query this
	// small is never either, so drop it rather than guess.
	if binary.BigEndian.Uint16(pkt[6:8])&0x3fff != 0 {
		return client, 0, nil, true
	}
	ulen := int(binary.BigEndian.Uint16(udp[4:6]))
	if ulen < 8 || ulen > len(udp) {
		return client, 0, nil, true
	}
	client = netip.AddrFrom4([4]byte(pkt[12:16]))
	return client, binary.BigEndian.Uint16(udp[0:2]), udp[8:ulen], true
}

// udpPacket builds an IPv4 UDP packet with both checksums.
func udpPacket(src, dst netip.Addr, sport, dport uint16, payload []byte) []byte {
	p := make([]byte, 28+len(payload))
	p[0] = 0x45 // IPv4, 20-byte header
	binary.BigEndian.PutUint16(p[2:4], uint16(len(p)))
	p[8] = 64 // TTL
	p[9] = 17 // UDP
	s, d := src.As4(), dst.As4()
	copy(p[12:16], s[:])
	copy(p[16:20], d[:])
	binary.BigEndian.PutUint16(p[10:12], checksum(p[:20], 0))

	u := p[20:]
	binary.BigEndian.PutUint16(u[0:2], sport)
	binary.BigEndian.PutUint16(u[2:4], dport)
	binary.BigEndian.PutUint16(u[4:6], uint16(len(u)))
	copy(u[8:], payload)
	// The pseudo-header: addresses, protocol, length.
	pseudo := sum(p[12:20], 0) + 17 + uint32(len(u))
	c := checksum(u, pseudo)
	if c == 0 {
		c = 0xffff // zero means "no checksum" in UDP
	}
	binary.BigEndian.PutUint16(u[6:8], c)
	return p
}

// sum adds b as big-endian 16-bit words onto acc.
func sum(b []byte, acc uint32) uint32 {
	for len(b) >= 2 {
		acc += uint32(binary.BigEndian.Uint16(b))
		b = b[2:]
	}
	if len(b) == 1 {
		acc += uint32(b[0]) << 8
	}
	return acc
}

// checksum is the Internet checksum of b, starting from acc.
func checksum(b []byte, acc uint32) uint16 {
	acc = sum(b, acc)
	for acc>>16 != 0 {
		acc = acc&0xffff + acc>>16
	}
	return ^uint16(acc)
}
