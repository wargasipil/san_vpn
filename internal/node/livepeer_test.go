package node_test

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"github.com/wargasipil/san_vpn/internal/invite"
	"github.com/wargasipil/san_vpn/internal/node"
)

// TestLivePeer is a hand-run check against a real member, such as one run as
// a service; it is skipped unless SAN_VPN_LIVE_INVITE holds an invite. It
// joins as a userspace member (no administrator, no interface), then pings
// SAN_VPN_LIVE_PING over the network every two seconds for
// SAN_VPN_LIVE_SECONDS (default 60), printing each answer:
//
//	SAN_VPN_LIVE_INVITE=sanvpn1_... SAN_VPN_LIVE_URL=http://127.0.0.1:18443 \
//	SAN_VPN_LIVE_PING=10.99.77.1 go test -run TestLivePeer -v ./internal/node
func TestLivePeer(t *testing.T) {
	blob := os.Getenv("SAN_VPN_LIVE_INVITE")
	if blob == "" {
		t.Skip("set SAN_VPN_LIVE_INVITE to run a live peer")
	}
	inv, err := invite.Decode(blob)
	if err != nil {
		t.Fatal(err)
	}
	if u := os.Getenv("SAN_VPN_LIVE_URL"); u != "" {
		inv.URL = u
	}
	target := netip.MustParseAddr(os.Getenv("SAN_VPN_LIVE_PING"))
	secs, _ := strconv.Atoi(os.Getenv("SAN_VPN_LIVE_SECONDS"))
	if secs <= 0 {
		secs = 60
	}
	ctx := context.Background()
	jctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	cfg, err := node.Join(jctx, inv, nil, nil)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	n := start(t, ctx, cfg)
	fmt.Printf("live peer %s %s joined\n", cfg.Name, cfg.IP)

	ok := 0
	end := time.Now().Add(time.Duration(secs) * time.Second)
	for seq := 1; time.Now().Before(end); seq++ {
		rtt, err := ping(n, target, seq)
		if err != nil {
			fmt.Printf("%s ping %s seq %d: %v\n", time.Now().Format("15:04:05"), target, seq, err)
		} else {
			ok++
			fmt.Printf("%s ping %s seq %d: reply in %s\n", time.Now().Format("15:04:05"), target, seq, rtt.Round(time.Millisecond))
		}
		time.Sleep(2 * time.Second)
	}
	fmt.Printf("live peer done: %d replies\n", ok)
	if ok == 0 {
		t.Fatalf("no reply from %s", target)
	}
}

func ping(n *testNode, target netip.Addr, seq int) (time.Duration, error) {
	c, err := n.net.Dial("ping4", target.String())
	if err != nil {
		return 0, err
	}
	defer c.Close()
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: 1234, Seq: seq, Data: []byte("san_vpn live peer")}}
	b, err := msg.Marshal(nil)
	if err != nil {
		return 0, err
	}
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	sent := time.Now()
	if _, err := c.Write(b); err != nil {
		return 0, err
	}
	buf := make([]byte, 1500)
	nr, err := c.Read(buf)
	if err != nil {
		return 0, err
	}
	reply, err := icmp.ParseMessage(1, buf[:nr])
	if err != nil {
		return 0, err
	}
	if reply.Type != ipv4.ICMPTypeEchoReply {
		return 0, fmt.Errorf("got %v", reply.Type)
	}
	return time.Since(sent), nil
}
