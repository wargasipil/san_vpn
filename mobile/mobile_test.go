package mobile

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/wargasipil/san_vpn/internal/invite"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/relay"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// These tests run the phone's core end to end on this machine: a relay on
// 127.0.0.1, a desktop member, and the phone's member on gVisor's userspace
// network stack in place of Android's tunnel (the "fake TUN"). Only the
// file descriptor wrapping (tun_linux.go) is left to the phone.

// recorder is the app's Callback.
type recorder struct {
	mu        sync.Mutex
	events    map[string][]string
	protected atomic.Int64
}

func (r *recorder) OnEvent(kind, data string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.events == nil {
		r.events = map[string][]string{}
	}
	r.events[kind] = append(r.events[kind], data)
}

func (r *recorder) Protect(fd int) bool {
	if fd <= 0 {
		return false
	}
	r.protected.Add(1)
	return true
}

func (r *recorder) saw(kind, sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events[kind] {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

type testRelay struct {
	store state.Store
	url   string
}

func startRelay(t *testing.T, ctx context.Context) *testRelay {
	t.Helper()
	store := state.File(filepath.Join(t.TempDir(), state.RelayFile))
	var st relay.State
	if err := store.Update(ctx, &st, func() error { return st.Init(relay.DefaultNetwork) }); err != nil {
		t.Fatal(err)
	}
	srv, err := relay.New(ctx, store, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler()) // 127.0.0.1 only
	t.Cleanup(ts.Close)
	go srv.Watch(ctx, 20*time.Millisecond)
	return &testRelay{store: store, url: ts.URL}
}

func (r *testRelay) invite(t *testing.T, name string) invite.Invite {
	t.Helper()
	var st relay.State
	var inv relay.Invite
	if err := r.store.Update(context.Background(), &st, func() error {
		var err error
		inv, err = st.NewInvite(name, time.Hour, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return invite.Invite{URL: r.url, RelayKey: st.PrivateKey.Public(), ID: inv.ID, Secret: inv.Secret, Name: name}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// echo serves a line-echo TCP server on a stack's overlay address.
func echo(t *testing.T, tnet *netstack.Net, ip netip.Addr, port int) {
	t.Helper()
	ln, err := tnet.ListenTCP(&net.TCPAddr{IP: ip.AsSlice(), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
}

func roundTrip(ctx context.Context, from *netstack.Net, to netip.Addr, port int, msg string) error {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := from.DialContextTCP(dctx, &net.TCPAddr{IP: to.AsSlice(), Port: port})
	if err != nil {
		return fmt.Errorf("dial %s: %w", to, err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, msg+"\n"); err != nil {
		return err
	}
	got, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(got) != msg {
		return fmt.Errorf("echo returned %q, want %q", got, msg)
	}
	return nil
}

// fakeUpstream is the phone's real name server: it answers every A query
// with 192.0.2.7, on 127.0.0.1.
func fakeUpstream(t *testing.T) (addr string, asked *atomic.Int64) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	asked = new(atomic.Int64)
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var p dnsmessage.Parser
			h, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, err := p.Question()
			if err != nil {
				continue
			}
			asked.Add(1)
			b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, RecursionAvailable: true})
			_ = b.StartQuestions()
			_ = b.Question(q)
			_ = b.StartAnswers()
			if q.Type == dnsmessage.TypeA {
				_ = b.AResource(dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: [4]byte{192, 0, 2, 7}})
			}
			out, _ := b.Finish()
			_, _ = pc.WriteTo(out, from)
		}
	}()
	return pc.LocalAddr().String(), asked
}

func testKey(b byte) []byte {
	k := make([]byte, KeySize)
	for i := range k {
		k[i] = b + byte(i)
	}
	return k
}

type profileJSON struct {
	Name      string       `json:"name"`
	Label     string       `json:"label"`
	FQDN      string       `json:"fqdn"`
	IP        netip.Addr   `json:"ip"`
	PrefixLen int          `json:"prefix_len"`
	Network   netip.Prefix `json:"network"`
	DNS       bool         `json:"dns"`
	DNSServer netip.Addr   `json:"dns_server"`
	Idle      int          `json:"idle_seconds"`
	MTU       int          `json:"mtu"`
}

func decode[T any](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v in %s", err, s)
	}
	return v
}

// The phone joins from the QR's text, comes up on its tunnel, and talks to
// a desktop member both ways, by address and by name, while every other
// name still resolves through the phone's own DNS server.
func TestPhoneJoinsAndTalksToDesktop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { Down(); SetCallback(nil); _ = SetUpstreamDNS("") })

	rec := &recorder{}
	SetCallback(rec)
	upstreamAddr, asked := fakeUpstream(t)
	if err := SetUpstreamDNS(upstreamAddr); err != nil {
		t.Fatal(err)
	}
	r := startRelay(t, ctx)
	dir := filepath.Join(t.TempDir(), "files")
	key := testKey(1)

	if p, err := Profile(dir); err != nil || p != "" {
		t.Fatalf("Profile before joining = %q, %v; want empty", p, err)
	}
	text, err := invite.Encode(r.invite(t, "phone"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Join(text, "", dir, []byte("short")); err == nil || !strings.Contains(err.Error(), "32 bytes") {
		t.Fatalf("Join with a short key: %v", err)
	}
	pj, err := Join(text, "Pixel 7", dir, key)
	if err != nil {
		t.Fatal(err)
	}
	prof := decode[profileJSON](t, pj)
	if prof.Name != "phone" || prof.Label != "Pixel 7" || prof.FQDN != "phone.vpn" || !prof.Network.Contains(prof.IP) ||
		prof.PrefixLen != 24 || !prof.DNS || prof.DNSServer != netip.MustParseAddr("10.77.0.254") || prof.MTU != MTU {
		t.Fatalf("Join gave %s", pj)
	}
	if strings.Contains(pj, "sealed") || strings.Contains(pj, "private") {
		t.Fatalf("the profile shown to the app carries the key: %s", pj)
	}
	if rec.protected.Load() == 0 {
		t.Fatal("the join request went out on a socket the app was not asked to protect")
	}
	// The key at rest is sealed: the file holds neither form of it.
	p, err := loadProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := p.config(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ProfileFile))
	if strings.Contains(string(raw), cfg.PrivateKey.String()) || strings.Contains(string(raw), cfg.PrivateKey.Hex()) {
		t.Fatal("profile.json holds the private key in the clear")
	}
	if _, err := p.config(testKey(2)); err == nil || !strings.Contains(err.Error(), "wrong key") {
		t.Fatalf("opening with another key: %v", err)
	}
	if _, err := Join(text, "", dir, key); err == nil || !strings.Contains(err.Error(), "already a member") {
		t.Fatalf("second Join: %v", err)
	}

	// A desktop member, as `san_vpn up` runs it.
	dcfg, err := node.Join(ctx, r.invite(t, "desk"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ddev, dnet, err := netstack.CreateNetTUN([]netip.Addr{dcfg.IP}, nil, MTU)
	if err != nil {
		t.Fatal(err)
	}
	dn, err := node.New(node.Options{Config: dcfg, TUN: ddev, Names: true})
	if err != nil {
		t.Fatal(err)
	}
	dctx, dstop := context.WithCancel(ctx)
	ddone := make(chan struct{})
	go func() { defer close(ddone); _ = dn.Run(dctx) }()
	t.Cleanup(func() { dstop(); <-ddone })

	// The phone, on a stack whose only DNS server is the network's, as
	// Android's VpnService gives it.
	pdev, pnet, err := netstack.CreateNetTUN([]netip.Addr{prof.IP}, []netip.Addr{prof.DNSServer}, MTU)
	if err != nil {
		t.Fatal(err)
	}
	if err := up(pdev, dir, testKey(9)); err == nil {
		t.Fatal("Up with the wrong key worked")
	}
	if err := up(pdev, dir, key); err != nil {
		t.Fatal(err)
	}
	if err := up(pdev, dir, key); err == nil || !strings.Contains(err.Error(), "already up") {
		t.Fatalf("second Up: %v", err)
	}

	type statusJSON struct {
		State   string     `json:"state"`
		Name    string     `json:"name"`
		IP      netip.Addr `json:"ip"`
		Online  int        `json:"online"`
		Members int        `json:"members"`
		RxBytes uint64     `json:"rx_bytes"`
		TxBytes uint64     `json:"tx_bytes"`
	}
	type memberJSON struct {
		Name   string     `json:"name"`
		FQDN   string     `json:"fqdn"`
		IP     netip.Addr `json:"ip"`
		Self   bool       `json:"self"`
		Online bool       `json:"online"`
	}
	eventually(t, "the phone to connect and see the desktop online", func() bool {
		s := decode[statusJSON](t, Status())
		return s.State == StateConnected && s.Online == 1
	})
	ms := decode[[]memberJSON](t, Members())
	if len(ms) != 2 || !ms[0].Self || ms[0].Name != "phone" || ms[1].Name != "desk" || ms[1].FQDN != "desk.vpn" || ms[1].IP != dcfg.IP || !ms[1].Online {
		t.Fatalf("Members = %s", Members())
	}

	echo(t, dnet, dcfg.IP, 7000)
	echo(t, pnet, prof.IP, 7001)
	if err := roundTrip(ctx, pnet, dcfg.IP, 7000, "phone to desk"); err != nil {
		t.Fatal(err)
	}
	if err := roundTrip(ctx, dnet, prof.IP, 7001, "desk to phone"); err != nil {
		t.Fatal(err)
	}

	// Names: a member's is answered by the core, any other goes upstream.
	lctx, lcancel := context.WithTimeout(ctx, 10*time.Second)
	defer lcancel()
	if got, err := pnet.LookupContextHost(lctx, "desk.vpn"); err != nil || len(got) != 1 || got[0] != dcfg.IP.String() {
		t.Fatalf("desk.vpn = %v, %v", got, err)
	}
	if asked.Load() != 0 {
		t.Fatal("a member's name went to the upstream server")
	}
	if got, err := pnet.LookupContextHost(lctx, "example.test"); err != nil || len(got) != 1 || got[0] != "192.0.2.7" {
		t.Fatalf("example.test = %v, %v", got, err)
	}
	if asked.Load() == 0 {
		t.Fatal("example.test was answered without asking upstream")
	}

	s := decode[statusJSON](t, Status())
	if s.RxBytes == 0 || s.TxBytes == 0 || s.Name != "phone" || s.IP != prof.IP || s.Members != 1 {
		t.Fatalf("Status = %s", Status())
	}
	eventually(t, "the events", func() bool {
		return rec.saw("state", `"connected"`) && rec.saw("members", `"desk"`) && rec.saw("traffic", "rx_bytes") && rec.saw("log", "connected to relay")
	})

	// The desktop goes away: the phone hears it.
	dstop()
	<-ddone
	eventually(t, "the desktop to show offline", func() bool {
		return rec.saw("members", `"name":"desk","fqdn":"desk.vpn","ip":"`+dcfg.IP.String()+`","online":false`)
	})

	Down()
	if s := decode[statusJSON](t, Status()); s.State != StateStopped || s.Name != "phone" {
		t.Fatalf("Status after Down = %s", Status())
	}
	if !rec.saw("state", `"stopped"`) || Members() != "[]" {
		t.Fatalf("after Down: stopped event %v, Members %s", rec.saw("state", `"stopped"`), Members())
	}

	// Settings, kept for the next Up.
	if err := SetIdle(10); err == nil {
		t.Fatal("SetIdle(10) took an idle time under the minimum")
	}
	if err := SetIdle(300); err != nil {
		t.Fatal(err)
	}
	if err := SetDNS(false); err != nil {
		t.Fatal(err)
	}
	pj, _ = Profile(dir)
	if prof := decode[profileJSON](t, pj); prof.Idle != 300 || prof.DNS || prof.DNSServer.IsValid() {
		t.Fatalf("Profile after settings = %s", pj)
	}

	if err := Leave(dir); err != nil {
		t.Fatal(err)
	}
	if p, err := Profile(dir); err != nil || p != "" {
		t.Fatalf("Profile after Leave = %q, %v", p, err)
	}
	if err := SetDNS(true); err == nil {
		t.Fatal("SetDNS after Leave found a profile")
	}
}

// On demand: SetIdle's setting reaches the node at the next Up.
func TestUpUsesTheSettings(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { Down(); SetCallback(nil) })
	r := startRelay(t, ctx)
	dir := t.TempDir()
	text, err := invite.Encode(r.invite(t, "tab"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Join(text, "", dir, testKey(3)); err != nil {
		t.Fatal(err)
	}
	if err := SetIdle(120); err != nil {
		t.Fatal(err)
	}
	p, _ := loadProfile(dir)
	dev, _, err := netstack.CreateNetTUN([]netip.Addr{p.IP}, nil, MTU)
	if err != nil {
		t.Fatal(err)
	}
	if err := up(dev, dir, testKey(3)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected", func() bool { return strings.Contains(Status(), `"state":"connected"`) })
	if !strings.Contains(Status(), `"idle_seconds":120`) {
		t.Fatalf("Status = %s", Status())
	}
}

func TestSetUpstreamDNS(t *testing.T) {
	t.Cleanup(func() { _ = SetUpstreamDNS("") })
	if err := SetUpstreamDNS(" 192.168.1.1, 2001:4860:4860::8888 ,10.0.0.1:5353"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(upstreams(), " "); got != "192.168.1.1:53 [2001:4860:4860::8888]:53 10.0.0.1:5353" {
		t.Fatalf("upstreams = %s", got)
	}
	if err := SetUpstreamDNS("dns.google"); err == nil {
		t.Fatal("a host name was taken as a DNS server")
	}
	if err := SetUpstreamDNS(""); err != nil || strings.Join(upstreams(), " ") != "1.1.1.1:53 8.8.8.8:53" {
		t.Fatalf("empty: %v %v", err, upstreams())
	}
}

// The sealed key is bound to its profile's public key.
func TestSealBindsThePublicKey(t *testing.T) {
	s, err := newSealer(testKey(5))
	if err != nil {
		t.Fatal(err)
	}
	priv, _ := wire.GenerateKey()
	other, _ := wire.GenerateKey()
	sealed, err := s.seal(priv[:], priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.open(sealed, other.Public()); err == nil {
		t.Fatal("a sealed key opened under another profile's public key")
	}
	got, err := s.open(sealed, priv.Public())
	if err != nil || string(got) != string(priv[:]) {
		t.Fatalf("open: %v", err)
	}
}

// Reconnect, the app's answer to a network change, dials again at once
// (well under the backoff a lost connection waits), and PingRelay times
// the relay.
func TestReconnectAndPingRelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { Down(); SetCallback(nil) })
	rec := &recorder{}
	SetCallback(rec)
	r := startRelay(t, ctx)
	dir := t.TempDir()
	text, err := invite.Encode(r.invite(t, "roam"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Join(text, "", dir, testKey(4)); err != nil {
		t.Fatal(err)
	}
	Reconnect() // not up: nothing to do
	ms, err := PingRelay()
	if err != nil || ms < 0 || ms > 5000 {
		t.Fatalf("PingRelay = %d, %v", ms, err)
	}
	p, _ := loadProfile(dir)
	dev, _, err := netstack.CreateNetTUN([]netip.Addr{p.IP}, nil, MTU)
	if err != nil {
		t.Fatal(err)
	}
	if err := up(dev, dir, testKey(4)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected", func() bool { return strings.Contains(Status(), `"state":"connected"`) })
	since := func() time.Time {
		return decode[struct {
			Since time.Time `json:"since"`
		}](t, Status()).Since
	}
	first := since()
	time.Sleep(10 * time.Millisecond)
	start := time.Now()
	Reconnect()
	eventually(t, "a new relay connection", func() bool {
		return strings.Contains(Status(), `"state":"connected"`) && since().After(first)
	})
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Fatalf("reconnecting took %v: it waited out a backoff", d)
	}
	if !rec.saw("log", "the network changed") {
		t.Fatal("no log line for the reconnect")
	}
	if strings.Contains(Status(), `"error"`) {
		t.Fatalf("a reconnect left an error: %s", Status())
	}
}
