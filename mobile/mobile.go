// Package mobile is san_vpn's core for the Android app, built into an AAR
// with gomobile (`android/builder.sh core`). The app's VpnService calls it;
// everything a member does -- WireGuard, the relay connection, on demand,
// the members' names -- is the same code `san_vpn up` runs on a PC.
//
// The calls, in the order the app makes them:
//
//	SetCallback(cb)                      events and socket protection
//	Profile(dataDir)                     "" before joining: show Join
//	Join(invite, name, dataDir, key)     once, from the scanned QR
//	Up(tunFd, dataDir, key)              from VpnService.establish()
//	Status() / Members()                 JSON for the screens
//	Reconnect()                          the phone's network changed
//	PingRelay()                          the relay's round trip, in ms
//	Down()                               the toggle, or onRevoke
//	SetIdle(s) / SetDNS(b)               settings, used at the next Up
//	Leave(dataDir)                       forget the membership
//
// gomobile turns the package into the Java class
// com.wargasipil.sanvpn.mobile.Mobile, with these as static methods. Every
// result that is more than a string or a number is JSON, so the Flutter
// side decodes one shape and gomobile's type limits never matter.
//
// The private key is kept sealed with key, 32 bytes the app holds in the
// Android Keystore (it generates them once, keeps them wrapped by a
// Keystore key, and hands the plain bytes to Join and Up). The file never
// holds the WireGuard key in the clear.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.zx2c4.com/wireguard/tun"

	"github.com/wargasipil/san_vpn/internal/invite"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// MTU is the tunnel MTU the app gives VpnService.Builder.setMtu: the one
// `san_vpn up` uses, so a phone and a PC agree on packet sizes.
const MTU = 1420

// MinIdleSeconds is the shortest on-demand idle time SetIdle takes, as
// `san_vpn up --idle` (0 stays connected).
const MinIdleSeconds = 30

// The connection states Status and the "state" event report.
const (
	StateStopped      = "stopped"      // not up
	StateConnecting   = "connecting"   // up, no relay connection yet (or lost: retrying)
	StateConnected    = "connected"    // up and connected to the relay
	StateAsleep       = "asleep"       // up, on demand, relay connection closed until needed
	StateDisconnected = "disconnected" // up, lost the relay, redialling
)

// Callback is what the app implements. Its methods are called from Go's
// own threads: post to the UI thread before touching widgets.
type Callback interface {
	// OnEvent tells the app something changed. kind is one of
	//   "state"   {"state","error"}            the connection
	//   "members" Members()'s JSON              someone joined, left, came online
	//   "traffic" {"rx_bytes","tx_bytes"}       totals, every 2 s while they move
	//   "log"     {"level","message"}           info and above, for a log screen
	// data is JSON.
	OnEvent(kind, data string)
	// Protect keeps the socket fd out of the VPN (VpnService.protect), so
	// the relay connection and forwarded DNS queries do not loop back into
	// the tunnel. It reports whether Android agreed.
	Protect(fd int) bool
}

var (
	mu       sync.Mutex
	cb       Callback
	upstream = defaultUpstream()
	run      *running
	// dir is the data folder of the last Profile, Join or Up, for the calls
	// that take none (Status, SetIdle, SetDNS).
	dir string
)

// running is a member that is up.
type running struct {
	node   *node.Node
	prof   *profile
	dir    string
	cancel context.CancelFunc
	done   chan struct{}
	err    error // what Run returned, once done is closed
}

// SetCallback sets (or, with nil, clears) where events and Protect go. Set
// it before Join and Up.
func SetCallback(c Callback) {
	mu.Lock()
	cb = c
	mu.Unlock()
}

func callback() Callback {
	mu.Lock()
	defer mu.Unlock()
	return cb
}

// SetUpstreamDNS sets the name servers that answer every name outside the
// members' domain, comma-separated ("192.168.1.1,8.8.8.8", IPv6 too, an
// optional :port): the phone's own servers, from the underlying network's
// LinkProperties. Empty goes back to 1.1.1.1 and 8.8.8.8. It applies at
// once, also while up.
func SetUpstreamDNS(servers string) error {
	var list []string
	for _, s := range strings.Split(servers, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			list = append(list, netip.AddrPortFrom(a, 53).String())
			continue
		}
		ap, err := netip.ParseAddrPort(s)
		if err != nil {
			return fmt.Errorf("dns server %q: want an address, or address:port", s)
		}
		list = append(list, ap.String())
	}
	if len(list) == 0 {
		list = defaultUpstream()
	}
	mu.Lock()
	upstream = list
	mu.Unlock()
	return nil
}

func defaultUpstream() []string { return []string{"1.1.1.1:53", "8.8.8.8:53"} }

func upstreams() []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), upstream...)
}

// Version is the core's version, as the AAR was stamped.
func Version() string { return version }

// version is set by `builder.sh core` with -ldflags -X.
var version = "dev"

// Profile returns the membership kept in dataDir as JSON (no private key),
// or "" when this phone has not joined yet.
func Profile(dataDir string) (string, error) {
	p, err := loadProfile(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	setDir(dataDir)
	return p.view(), nil
}

// Join trades an invite (the "sanvpn1_..." text of the QR) for membership
// and keeps it in dataDir, the private key sealed with key. name is how the
// app labels this phone; empty means the name the relay gives it, which
// is the invite's (`san_vpn relay invite <name>`): the relay decides the
// name the other members see. It returns Profile's JSON.
func Join(inviteText, name, dataDir string, key []byte) (string, error) {
	if _, err := newSealer(key); err != nil {
		return "", err
	}
	if _, err := loadProfile(dataDir); err == nil {
		return "", errors.New("this phone is already a member; leave first to join another network")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	inv, err := invite.Decode(inviteText)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := node.Join(ctx, inv, nil, httpClient())
	if err != nil {
		return "", err
	}
	p, err := newProfile(cfg, strings.TrimSpace(name), key)
	if err != nil {
		return "", err
	}
	if err := p.save(dataDir); err != nil {
		return "", err
	}
	setDir(dataDir)
	return p.view(), nil
}

// Up brings the membership in dataDir onto the network on the tunnel tunFd,
// the file descriptor of VpnService.Builder.establish(), detached
// (ParcelFileDescriptor.detachFd): Go owns and closes it from here on. The
// app builds the tunnel from Profile: address ip/bits, a route for
// network only (split tunnel), MTU, and with names on (SetDNS) the DNS
// server dns_server. It returns once the member runs; connecting goes on in
// the background and shows in "state" events.
func Up(tunFd int, dataDir string, key []byte) error {
	dev, err := tunFromFD(tunFd)
	if err != nil {
		return err
	}
	if err := up(dev, dataDir, key); err != nil {
		_ = dev.Close()
		return err
	}
	return nil
}

// up runs the member on dev, any tunnel: the phone's, or a test's.
func up(dev tun.Device, dataDir string, key []byte) error {
	mu.Lock()
	busy := run != nil
	mu.Unlock()
	if busy {
		return errors.New("already up; Down first")
	}
	p, err := loadProfile(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("this phone has not joined a network yet")
	}
	if err != nil {
		return err
	}
	cfg, err := p.config(key)
	if err != nil {
		return err
	}
	r := &running{prof: p, dir: dataDir, done: make(chan struct{})}
	w := newWatcher(r)
	n, err := node.New(node.Options{
		Config:     cfg,
		TUN:        dev,
		Log:        slog.New(&eventLog{level: slog.LevelInfo}),
		HTTPClient: httpClient(),
		OnChange:   w.poke,
		Names:      p.DNS,
		ForwardDNS: forwardDNS,
		Domain:     p.Domain,
		Idle:       time.Duration(p.Idle) * time.Second,
		Poll:       time.Duration(p.IdlePoll) * time.Second,
	})
	if err != nil {
		return err
	}
	r.node = n
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel

	mu.Lock()
	if run != nil { // another Up won the race
		mu.Unlock()
		cancel()
		_ = n.Run(ctx) // closes the device
		return errors.New("already up; Down first")
	}
	run, dir = r, dataDir
	mu.Unlock()

	go func() {
		r.err = n.Run(ctx)
		close(r.done)
	}()
	go w.loop(ctx)
	return nil
}

// Down takes the member off the network and closes the tunnel. Safe when
// not up.
func Down() {
	mu.Lock()
	r := run
	mu.Unlock()
	if r == nil {
		return
	}
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(10 * time.Second):
	}
	mu.Lock()
	if run == r {
		run = nil
	}
	mu.Unlock()
	emit("state", stateJSON(StateStopped, ""))
}

// Reconnect drops the relay connection and dials again at once: the app
// calls it from its ConnectivityManager callback when the phone's default
// network changes (Wi-Fi to mobile data and back), so the member does not
// sit on a dead connection until the keepalive notices. Safe when not up.
func Reconnect() {
	mu.Lock()
	r := run
	mu.Unlock()
	if r != nil {
		r.node.Reconnect()
	}
}

// PingRelay measures the round trip to the relay in milliseconds: an HTTP
// request to the relay's front page on a connection already open, on a
// protected socket (outside the tunnel). It works whether up or not, and
// does not wake an on-demand member.
func PingRelay() (int, error) {
	mu.Lock()
	d := dir
	mu.Unlock()
	if d == "" {
		return 0, errors.New("no profile open: call Profile, Join or Up first")
	}
	p, err := loadProfile(d)
	if err != nil {
		return 0, err
	}
	return pingURL(httpClient(), strings.TrimRight(p.RelayURL, "/")+"/", p.Headers)
}

// pingURL times the second of two GETs, so the time is one round trip and
// not the TCP and TLS handshakes of the first.
func pingURL(c *http.Client, url string, headers map[string]string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	get := func() (time.Duration, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return 0, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		start := time.Now()
		resp, err := c.Do(req)
		if err != nil {
			return 0, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return time.Since(start), nil
	}
	if _, err := get(); err != nil {
		return 0, err
	}
	d, err := get()
	if err != nil {
		return 0, err
	}
	return int(d.Round(time.Millisecond) / time.Millisecond), nil
}

// Leave forgets the membership kept in dataDir, after taking it down. The
// relay still lists the phone until the relay's owner runs
// `san_vpn relay remove <name>`; joining again needs a new invite.
func Leave(dataDir string) error {
	Down()
	if err := removeProfile(dataDir); err != nil {
		return err
	}
	mu.Lock()
	if dir == dataDir {
		dir = ""
	}
	mu.Unlock()
	return nil
}

// SetIdle makes the member on demand: after seconds with no traffic it
// closes its relay connection, and opens it again when the phone sends or
// another member calls. 0 stays connected. Kept in the profile; it applies
// at the next Up (the app restarts the tunnel).
func SetIdle(seconds int) error {
	if seconds < 0 || (seconds > 0 && seconds < MinIdleSeconds) {
		return fmt.Errorf("idle %d s: at least %d s, or 0 to stay connected", seconds, MinIdleSeconds)
	}
	return updateProfile(func(p *profile) { p.Idle = seconds })
}

// SetDNS turns the members' names (office.vpn) on or off. On, the app
// gives VpnService the profile's dns_server, and every lookup goes there:
// members' names are answered by the core, the rest forwarded to
// SetUpstreamDNS's servers. Kept in the profile; it applies at the next Up.
func SetDNS(on bool) error {
	return updateProfile(func(p *profile) { p.DNS = on })
}

func updateProfile(f func(*profile)) error {
	mu.Lock()
	d := dir
	mu.Unlock()
	if d == "" {
		return errors.New("no profile open: call Profile, Join or Up first")
	}
	p, err := loadProfile(d)
	if err != nil {
		return err
	}
	f(p)
	return p.save(d)
}

func setDir(d string) {
	mu.Lock()
	dir = d
	mu.Unlock()
}

// httpClient dials the relay on sockets Android keeps out of the tunnel.
func httpClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: protect}
	t.DialContext = d.DialContext
	return &http.Client{Transport: t}
}

// protect hands each new socket to the app's Protect before it connects.
func protect(_, _ string, c syscall.RawConn) error {
	p := callback()
	if p == nil {
		return nil // tests, or an app that excludes itself from the VPN
	}
	var ok bool
	if err := c.Control(func(fd uintptr) { ok = p.Protect(int(fd)) }); err != nil {
		return err
	}
	if !ok {
		return errors.New("android would not keep the socket out of the VPN (VpnService.protect)")
	}
	return nil
}

// forwardDNS asks the upstream servers in turn, on protected sockets.
func forwardDNS(ctx context.Context, query []byte) ([]byte, error) {
	var last error
	d := &net.Dialer{Control: protect}
	for _, s := range upstreams() {
		resp, err := exchange(ctx, d, s, query)
		if err == nil {
			return resp, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func exchange(ctx context.Context, d *net.Dialer, server string, query []byte) ([]byte, error) {
	c, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	deadline := time.Now().Add(2 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = c.SetDeadline(deadline)
	if _, err := c.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		// The answer to this query, not a stray one: same id.
		if n >= 2 && buf[0] == query[0] && buf[1] == query[1] {
			return append([]byte(nil), buf[:n]...), nil
		}
	}
}

func emit(kind, data string) {
	if c := callback(); c != nil {
		c.OnEvent(kind, data)
	}
}

func stateJSON(state, errText string) string {
	b, _ := json.Marshal(struct {
		State string `json:"state"`
		Error string `json:"error,omitempty"`
	}{state, errText})
	return string(b)
}

// dnsServer is the network's DNS address for a network, or the zero Addr.
func dnsServer(network netip.Prefix) netip.Addr {
	a, _ := wire.DNSAddr(network)
	return a
}
