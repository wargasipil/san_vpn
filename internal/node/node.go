package node

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"

	"github.com/wargasipil/san_vpn/internal/names"
	"github.com/wargasipil/san_vpn/internal/wire"
)

const (
	backoffMin = time.Second
	backoffMax = 30 * time.Second
	// renewRetry is the wait between attempts to renew a connection before
	// the relay's session limit; the old connection carries on meanwhile.
	renewRetry = 30 * time.Second
	// writeTimeout bounds one write to the relay; past it the connection is
	// treated as dead and redialled.
	writeTimeout = 15 * time.Second
)

// Options configure a node.
type Options struct {
	Config *Config
	// TUN is the interface WireGuard reads from and writes to: a real one in
	// production, a userspace network stack in tests.
	TUN tun.Device
	Log *slog.Logger
	// HTTPClient dials the relay. Nil means http.DefaultClient.
	HTTPClient *http.Client
	// OnChange, if set, is called when the connection or the member list
	// changes, so a status display can refresh at once. It must not block.
	OnChange func()
	// Names makes the node answer DNS queries for the members' names
	// (office.vpn) at the network's DNS address, inside the tunnel. Pointing
	// the operating system at it is osnet's job.
	Names bool
	// Idle, when set, makes the node on demand: after this long with no
	// WireGuard packet either way it closes its relay connection, and opens
	// it again when it has a packet to send or when the relay says another
	// member sent it one. Zero keeps the connection open all the time.
	Idle time.Duration
	// Poll is how often a sleeping node asks the relay whether anyone
	// wants it. Zero means DefaultPoll.
	Poll time.Duration
	// ForwardDNS, with Names, sends the queries for names outside the
	// members' domain on to a real name server instead of refusing them:
	// for a phone, whose every lookup goes to the network's DNS address
	// (names.InterceptForward). Nil refuses them, as on a desktop, whose
	// operating system sends only the members' domain there.
	ForwardDNS names.Forward
	// Domain is the members' domain until the first member list names it,
	// for ForwardDNS; empty means wire.DefaultDomain.
	Domain string
}

// DefaultIdle and DefaultPoll are the on-demand settings `up` offers.
const (
	DefaultIdle = 5 * time.Minute
	DefaultPoll = 15 * time.Second
)

// Node is a running member.
type Node struct {
	o    Options
	log  *slog.Logger
	bind *relayBind
	dev  *device.Device
	// names is the members' names as the last member list gave them; nil
	// before the first, or without Options.Names.
	names atomic.Pointer[names.Table]

	// idleClose is set by the idle watch when it ends a session so the
	// node can sleep.
	idleClose atomic.Bool
	// warned is the last poll problem logged, so each is said once.
	warned atomic.Pointer[string]
	// kicks counts Reconnect calls; kick wakes whoever waits on one. A
	// session or backoff wait that started before the latest kick ends.
	kicks atomic.Uint64
	kick  chan struct{}

	mu        sync.Mutex
	asleep    bool      // on demand, with the relay connection closed
	slept     time.Time // when it went to sleep
	peers     map[wire.Key]netip.Addr
	conns     map[wire.Key]uint64 // last relay connection seen per peer
	fresh     bool                // no member list applied since we (re)connected
	resumed   uint64              // the relay connection id a wake asked to carry on with
	netmap    *wire.Netmap
	connected bool
	since     time.Time
	lastErr   string
}

// New creates the WireGuard device on o.TUN. Nothing is sent until Run.
func New(o Options) (*Node, error) {
	if err := o.Config.Validate(); err != nil {
		return nil, err
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.HTTPClient == nil {
		o.HTTPClient = http.DefaultClient
	}
	if o.Poll <= 0 {
		o.Poll = DefaultPoll
	}
	if o.Idle < 0 {
		o.Idle = 0
	}
	n := &Node{o: o, log: o.Log, bind: newRelayBind(), peers: map[wire.Key]netip.Addr{}, conns: map[wire.Key]uint64{},
		kick: make(chan struct{}, 1)}

	dev := o.TUN
	if server, ok := wire.DNSAddr(o.Config.Network); o.Names && ok && server != o.Config.IP {
		if o.ForwardDNS != nil {
			domain := o.Domain
			if domain == "" {
				domain = wire.DefaultDomain
			}
			dev = names.InterceptForward(dev, server, n.names.Load, domain, o.ForwardDNS)
		} else {
			dev = names.Intercept(dev, server, n.names.Load)
		}
	}
	wglog := o.Log.With("component", "wireguard")
	n.dev = device.NewDevice(dev, n.bind, &device.Logger{
		Verbosef: func(f string, a ...any) { wglog.Debug(fmt.Sprintf(f, a...)) },
		Errorf:   func(f string, a ...any) { wglog.Warn(fmt.Sprintf(f, a...)) },
	})
	if err := n.dev.IpcSet("private_key=" + o.Config.PrivateKey.Hex() + "\n"); err != nil {
		n.dev.Close()
		return nil, fmt.Errorf("configure wireguard: %w", err)
	}
	if err := n.dev.Up(); err != nil {
		n.dev.Close()
		return nil, fmt.Errorf("start wireguard: %w", err)
	}
	return n, nil
}

// Run keeps the node connected to the relay until ctx ends, then shuts the
// device down. A lost connection is redialled with backoff; it is never an
// error, because a relay restart or a network change is ordinary. A
// connection the relay will end at its session limit is renewed before then,
// without a gap. An on-demand node (Options.Idle) closes its connection when
// idle and sleeps until it is wanted; see sleep.
func (n *Node) Run(ctx context.Context) error {
	defer n.dev.Close()
	backoff := backoffMin
	var resume uint64
	for {
		start := time.Now()
		gen := n.kicks.Load()
		l, err := n.connect(ctx, resume)
		// A node woken by a packet queued what it had to send; from here on,
		// without a connection, sends fail as usual again.
		n.bind.asleep.Store(false)
		if err == nil {
			n.log.Info("connected to relay", "relay", n.o.Config.RelayURL, "ip", n.o.Config.IP)
			n.setConnected(true, resume)
			resume = 0
			for l != nil {
				l, err = n.session(ctx, l, gen)
			}
			n.setConnected(false, 0)
		}
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errIdle) {
			n.log.Info("no traffic; closed the relay connection until there is some", "idle", n.o.Idle)
			if !n.sleep(ctx) {
				return nil
			}
			// Sleeping is not restarting: carry on as the same connection,
			// so no peer starts its WireGuard session with us over -- that
			// would drop the very handshake that woke us. A relay that
			// cannot resume gives a new id, and then everyone resets as
			// after any reconnect.
			resume = n.selfConn()
			backoff = backoffMin
			continue
		}
		if n.kicks.Load() != gen {
			// Reconnect: the phone changed networks. Dial again at once,
			// over the new one; not an error.
			n.log.Info("the network changed; reconnecting to the relay")
			backoff = backoffMin
			continue
		}
		n.setError(err)
		n.log.Warn("relay connection lost", "err", err)
		if time.Since(start) > time.Minute {
			backoff = backoffMin
		}
		if !n.wait(ctx, jitter(backoff), n.kicks.Load()) {
			return nil
		}
		backoff = min(backoff*2, backoffMax)
	}
}

// Reconnect drops the relay connection and dials again at once, also
// cutting a backoff wait short: for a phone whose network changed (Wi-Fi
// to mobile data), where the old connection is dead but would take the
// keepalive's timeout to notice. A sleeping on-demand node stays asleep;
// its next poll already goes over the new network.
func (n *Node) Reconnect() {
	n.kicks.Add(1)
	select {
	case n.kick <- struct{}{}:
	default:
	}
}

// kicked reports whether Reconnect was called since gen.
func (n *Node) kicked(gen uint64) bool { return n.kicks.Load() != gen }

// wait sleeps for d, and says false when ctx ended. A Reconnect after gen
// ends it early.
func (n *Node) wait(ctx context.Context, d time.Duration, gen uint64) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case <-n.kick:
			if n.kicked(gen) {
				return true
			}
		}
	}
}

// watchKick cancels a session when Reconnect is called after gen.
func (n *Node) watchKick(ctx context.Context, cancel context.CancelFunc, gen uint64) {
	for {
		if n.kicked(gen) {
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-n.kick:
		}
	}
}

// dial opens the WebSocket to the relay.
func dial(ctx context.Context, cfg *Config, client *http.Client) (*websocket.Conn, error) {
	h := http.Header{}
	setHeaders(h, cfg.Headers)
	dctx, cancel := context.WithTimeout(ctx, wire.HandshakeTimeout)
	defer cancel()
	c, _, err := websocket.Dial(dctx, cfg.RelayURL+wire.ConnectPath, &websocket.DialOptions{
		HTTPClient:      client,
		HTTPHeader:      h,
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", cfg.RelayURL, err)
	}
	c.SetReadLimit(wire.ReadLimit)
	return c, nil
}

// Probe checks that the relay is reachable, is the relay this node joined,
// and accepts this node's key -- without becoming the node's connection, so
// it is safe while `up` runs.
func Probe(ctx context.Context, cfg *Config, client *http.Client) error {
	if client == nil {
		client = http.DefaultClient
	}
	c, err := dial(ctx, cfg, client)
	if err != nil {
		return err
	}
	defer c.CloseNow()
	if _, err := handshake(ctx, c, cfg, true, 0); err != nil {
		return err
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	return nil
}

// link is a connection to the relay that has passed the handshake.
type link struct {
	c *websocket.Conn
	// renewAfter is when to replace it, as the relay asked; 0 for never.
	renewAfter time.Duration
}

// connect dials the relay and runs the handshake. resume is the relay
// connection id being renewed, or 0 for a fresh start.
func (n *Node) connect(ctx context.Context, resume uint64) (*link, error) {
	c, err := dial(ctx, n.o.Config, n.o.HTTPClient)
	if err != nil {
		return nil, err
	}
	renew, err := handshake(ctx, c, n.o.Config, false, resume)
	if err != nil {
		_ = c.CloseNow()
		return nil, err
	}
	return &link{c: c, renewAfter: renew}, nil
}

// session carries traffic over one connection until it fails, or until a
// renewal has replaced it; then it returns the new connection to carry on
// with.
func (n *Node) session(ctx context.Context, l *link, gen uint64) (*link, error) {
	c := l.c
	defer c.CloseNow()

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); n.watchKick(sctx, cancel, gen) }()
	go func() { defer wg.Done(); n.writeLoop(sctx, cancel, c) }()
	go func() { defer wg.Done(); wire.Keepalive(sctx, c, wire.KeepaliveInterval, wire.KeepaliveTimeout) }()
	if n.o.Idle > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if n.watchIdle(sctx) {
				n.idleClose.Store(true)
				cancel()
			}
		}()
	}
	r := n.scheduleRenewal(ctx, l.renewAfter, cancel)

	var err error
	for err == nil {
		var typ websocket.MessageType
		var b []byte
		if typ, b, err = c.Read(sctx); err == nil {
			_, err = n.handle(typ, b)
		}
	}
	cancel()
	wg.Wait() // the next session's writer must not race this one's
	next := r.finish()
	if n.idleClose.Swap(false) {
		if next != nil {
			_ = next.c.CloseNow() // a renewal that raced the idle close
		}
		return nil, errIdle
	}
	if n.kicked(gen) {
		if next != nil {
			_ = next.c.CloseNow() // a renewal on the old network
		}
		return nil, err
	}
	if next != nil {
		return next, nil
	}
	return nil, err
}

// handle acts on one message from the relay, and says whether it was a
// member list.
func (n *Node) handle(typ websocket.MessageType, b []byte) (bool, error) {
	if typ == websocket.MessageBinary {
		from, packet, err := wire.SplitFrame(b)
		if err == nil {
			n.bind.deliver(from, packet)
		}
		return false, nil
	}
	m, err := wire.ParseMessage(b)
	if err != nil {
		return false, err
	}
	switch m.Type {
	case wire.TypeNetmap:
		if m.Netmap != nil {
			n.applyNetmap(m.Netmap)
			return true, nil
		}
	case wire.TypeError:
		return false, fmt.Errorf("relay: %s", m.Error)
	}
	return false, nil
}

// renewal replaces a connection before the relay's session limit ends it.
type renewal struct {
	timer *time.Timer
	ended chan struct{} // closed by finish: the old connection is gone

	mu      sync.Mutex
	stopped bool
	started bool
	done    chan struct{} // closed when a started renewal has finished
	next    *link
}

// scheduleRenewal starts the next connection a little before after, with
// jitter so members that connected together do not renew together.
// cancelOld ends the current session once the next one is in place.
func (n *Node) scheduleRenewal(ctx context.Context, after time.Duration, cancelOld func()) *renewal {
	r := &renewal{ended: make(chan struct{}), done: make(chan struct{})}
	if after <= 0 {
		return r
	}
	// Somewhere in the last twentieth before after.
	r.timer = time.AfterFunc(after-(jitter(after/10)-after/20), func() {
		r.mu.Lock()
		if r.stopped {
			r.mu.Unlock()
			return
		}
		r.started = true
		r.mu.Unlock()
		defer close(r.done)
		r.next = n.renew(ctx, r.ended, cancelOld)
	})
	return r
}

// finish cancels a renewal that has not started, or waits for one that has,
// and returns the connection it made, if any.
func (r *renewal) finish() *link {
	if r.timer != nil {
		r.timer.Stop()
	}
	r.mu.Lock()
	r.stopped = true
	started := r.started
	r.mu.Unlock()
	if !started {
		return nil
	}
	close(r.ended)
	<-r.done
	return r.next
}

// renew opens the next connection while the current one still carries
// traffic, and switches once the relay has made it this node's connection --
// it says so with a member list. Until then both stay open, so no packet waits
// on a dial. It retries until it succeeds or the current connection is gone.
func (n *Node) renew(ctx context.Context, ended <-chan struct{}, cancelOld func()) *link {
	for {
		next, err := n.connect(ctx, n.selfConn())
		if err == nil {
			if err = n.awaitNetmap(ctx, next.c); err == nil {
				n.log.Info("renewed the relay connection")
				cancelOld()
				return next
			}
			_ = next.c.CloseNow()
		}
		if ctx.Err() != nil {
			return nil
		}
		n.log.Warn("renew relay connection", "err", err)
		select {
		case <-ctx.Done():
			return nil
		case <-ended:
			return nil
		case <-time.After(renewRetry):
		}
	}
}

// awaitNetmap reads a new connection up to the relay's first member list.
// Packets that arrive before it are delivered as usual.
func (n *Node) awaitNetmap(ctx context.Context, c *websocket.Conn) error {
	actx, cancel := context.WithTimeout(ctx, wire.HandshakeTimeout)
	defer cancel()
	for {
		typ, b, err := c.Read(actx)
		if err != nil {
			return err
		}
		netmap, err := n.handle(typ, b)
		if err != nil || netmap {
			return err
		}
	}
}

// selfConn is this node's relay connection id, as the last member list gave it.
func (n *Node) selfConn() uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.netmap == nil {
		return 0
	}
	return n.netmap.Self.Conn
}

// handshake proves our key to the relay and checks the relay's proof against
// the key our invite named. It returns when the relay asks the connection to
// be renewed.
func handshake(ctx context.Context, c *websocket.Conn, cfg *Config, probe bool, resume uint64) (time.Duration, error) {
	hctx, cancel := context.WithTimeout(ctx, wire.HandshakeTimeout)
	defer cancel()

	ch, err := wire.ReadMessage(hctx, c)
	if err != nil {
		return 0, fmt.Errorf("handshake: %w", err)
	}
	if ch.Type != wire.TypeChallenge || len(ch.Nonce) != wire.NonceSize {
		return 0, errors.New("handshake: relay did not send a challenge")
	}
	nonce := make([]byte, wire.NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return 0, err
	}
	shared, err := cfg.PrivateKey.Shared(cfg.RelayKey)
	if err != nil {
		return 0, err
	}
	pub := cfg.PrivateKey.Public()
	auth := wire.Message{
		Type:      wire.TypeAuth,
		Nonce:     nonce,
		PublicKey: &pub,
		Version:   wire.ProtocolVersion,
		Proof:     wire.Proof(shared, wire.RoleNode, ch.Nonce, nonce),
		Probe:     probe,
		Resume:    resume,
	}
	if err := wire.WriteMessage(hctx, c, auth); err != nil {
		return 0, fmt.Errorf("handshake: %w", err)
	}

	w, err := wire.ReadMessage(hctx, c)
	if err != nil {
		return 0, fmt.Errorf("handshake: %w", err)
	}
	if w.Type == wire.TypeError {
		return 0, fmt.Errorf("relay refused us: %s", w.Error)
	}
	if w.Type != wire.TypeWelcome || !hmac.Equal(w.Proof, wire.Proof(shared, wire.RoleRelay, ch.Nonce, nonce)) {
		// Whatever answered does not hold the relay key from our invite.
		return 0, errors.New("handshake: the relay could not prove it is the relay this node joined")
	}
	return time.Duration(w.RenewAfterMs) * time.Millisecond, nil
}

func (n *Node) writeLoop(ctx context.Context, cancel context.CancelFunc, c *websocket.Conn) {
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-n.bind.out:
			wctx, wcancel := context.WithTimeout(ctx, writeTimeout)
			err := c.Write(wctx, websocket.MessageBinary, b)
			wcancel()
			if err != nil {
				return
			}
		}
	}
}

// applyNetmap makes WireGuard's peers match the relay's member list.
func (n *Node) applyNetmap(nm *wire.Netmap) {
	cfg := n.o.Config
	self := cfg.PrivateKey.Public()
	if nm.Self.PublicKey == self && nm.Self.IP != cfg.IP {
		n.log.Warn("relay lists this node at a different address", "relay_says", nm.Self.IP, "configured", cfg.IP)
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	// Sessions to start over. A peer whose relay connection changed may have
	// restarted, and its old session is then dead on one side only. And when
	// we ourselves have just reconnected, every peer resets its session with
	// us on seeing that, so we reset ours with all of them to match. Either
	// way the next packet starts a fresh handshake, instead of WireGuard
	// waiting out fifteen seconds of silence to find out.
	want := make(map[wire.Key]netip.Addr, len(nm.Peers))
	reset := map[wire.Key]bool{}
	fresh := n.fresh && (n.resumed == 0 || nm.Self.Conn != n.resumed)
	n.resumed = 0
	for _, p := range nm.Peers {
		if p.PublicKey == self || !cfg.Network.Contains(p.IP) || p.IP == cfg.IP {
			continue
		}
		want[p.PublicKey] = p.IP
		if p.Conn != 0 {
			if old := n.conns[p.PublicKey]; fresh || (old != 0 && old != p.Conn) {
				reset[p.PublicKey] = true
			}
			n.conns[p.PublicKey] = p.Conn
		}
	}
	n.fresh = false
	for k := range n.conns {
		if _, ok := want[k]; !ok {
			delete(n.conns, k)
		}
	}

	if set := peerUpdate(n.peers, want, reset); set != "" {
		if err := n.dev.IpcSet(set); err != nil {
			n.log.Error("configure peers", "err", err)
			return
		}
	}
	n.peers = want
	n.netmap = nm
	if n.o.Names {
		t := names.FromNetmap(nm)
		if server, ok := wire.DNSAddr(nm.Network); ok && !t.Server.IsValid() {
			if old := n.names.Load(); old == nil || old.Server.IsValid() {
				n.log.Warn("names are off: a member holds the network's DNS address, which relays before names gave out", "address", server)
			}
		}
		n.names.Store(t)
	}
	n.log.Debug("member list", "peers", len(want))
	n.changed()
}

// Names is the members' names, as the node answers for them: nil before the
// first member list, or when the node was not asked to (Options.Names).
func (n *Node) Names() *names.Table { return n.names.Load() }

func (n *Node) changed() {
	if n.o.OnChange != nil {
		n.o.OnChange()
	}
}

// setConnected records the connection coming up or going down. resumed is
// the relay connection id a woken node asked to carry on with, or 0.
func (n *Node) setConnected(v bool, resumed uint64) {
	if v {
		n.bind.touch() // idleness counts from the connection
	}
	n.bind.connected.Store(v)
	n.mu.Lock()
	n.connected = v
	if v {
		n.since = time.Now()
		n.lastErr = ""
		n.fresh = true
		n.resumed = resumed
	}
	n.mu.Unlock()
	n.changed()
}

func (n *Node) setError(err error) {
	n.mu.Lock()
	if err != nil {
		n.lastErr = err.Error()
	}
	n.mu.Unlock()
	n.changed()
}

// Status is a snapshot of the node, as `san_vpn status` shows it.
type Status struct {
	Updated   time.Time    `json:"updated"`
	PID       int          `json:"pid"`
	Name      string       `json:"name"`
	IP        netip.Addr   `json:"ip"`
	Network   netip.Prefix `json:"network"`
	Relay     string       `json:"relay"`
	Connected bool         `json:"connected"`
	Since     time.Time    `json:"since,omitzero"`
	LastError string       `json:"last_error,omitempty"`
	// Idle is the on-demand setting: how long without traffic before the
	// node closes its relay connection. Zero for a node always connected.
	Idle time.Duration `json:"idle,omitempty"`
	// Asleep is an on-demand node that has closed its relay connection;
	// AsleepSince says since when. LastActivity is the last WireGuard
	// packet either way, set for on-demand nodes.
	Asleep       bool      `json:"asleep,omitempty"`
	AsleepSince  time.Time `json:"asleep_since,omitzero"`
	LastActivity time.Time `json:"last_activity,omitzero"`
	// Domain and DNS say where the members' names are answered: office.vpn
	// at 10.77.0.254. Empty when names are off.
	Domain string       `json:"domain,omitempty"`
	DNS    netip.Addr   `json:"dns,omitzero"`
	Peers  []PeerStatus `json:"peers"`
}

// PeerStatus is one other member.
type PeerStatus struct {
	Name      string     `json:"name"`
	IP        netip.Addr `json:"ip"`
	PublicKey wire.Key   `json:"public_key"`
	// Online is the relay's word: it has a connection from this peer.
	Online bool `json:"online"`
	// Asleep is the relay's word too: no connection, but the peer polls,
	// so a packet to it wakes it. False from relays older than on demand.
	Asleep bool `json:"asleep,omitempty"`
	// LastHandshake is WireGuard's: when the encrypted session with this
	// peer was last renewed. Unlike Online, it proves the path end to end.
	LastHandshake time.Time `json:"last_handshake,omitzero"`
	RxBytes       uint64    `json:"rx_bytes"`
	TxBytes       uint64    `json:"tx_bytes"`
}

// Status reports the node's state now.
func (n *Node) Status() Status {
	dump, _ := n.dev.IpcGet()
	stats := parseStats(dump)

	n.mu.Lock()
	defer n.mu.Unlock()
	cfg := n.o.Config
	st := Status{
		Updated:   time.Now(),
		PID:       os.Getpid(),
		Name:      cfg.Name,
		IP:        cfg.IP,
		Network:   cfg.Network,
		Relay:     cfg.RelayURL,
		Connected: n.connected,
		LastError: n.lastErr,
		Peers:     []PeerStatus{},
	}
	if n.connected {
		st.Since = n.since
	}
	if n.o.Idle > 0 {
		st.Idle, st.LastActivity = n.o.Idle, n.bind.lastActivity()
		if n.asleep {
			st.Asleep, st.AsleepSince = true, n.slept
		}
	}
	if t := n.names.Load(); t != nil && t.Server.IsValid() {
		st.Domain, st.DNS = t.Domain, t.Server
	}
	if n.netmap != nil {
		for _, p := range n.netmap.Peers {
			if _, ok := n.peers[p.PublicKey]; !ok {
				continue
			}
			s := stats[p.PublicKey]
			st.Peers = append(st.Peers, PeerStatus{
				Name: p.Name, IP: p.IP, PublicKey: p.PublicKey, Online: p.Online, Asleep: p.Asleep && !p.Online,
				LastHandshake: s.LastHandshake, RxBytes: s.RxBytes, TxBytes: s.TxBytes,
			})
		}
	}
	return st
}

// jitter spreads reconnects over [d/2, d) so nodes cut off by one relay
// restart do not all come back in the same instant.
func jitter(d time.Duration) time.Duration {
	half := int64(d / 2)
	r, err := rand.Int(rand.Reader, big.NewInt(half))
	if err != nil {
		return d
	}
	return time.Duration(half + r.Int64())
}
