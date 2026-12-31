package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/wargasipil/san_vpn/internal/member"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// States of the connection, as Status.State says them.
const (
	// StateStopped: no network is up, here or elsewhere.
	StateStopped = "stopped"
	// StateStarting: Connect is making the tunnel.
	StateStarting = "starting"
	// StateConnecting: the tunnel is up and dialling the relay.
	StateConnecting = "connecting"
	// StateConnected: connected to the relay.
	StateConnected = "connected"
	// StateAsleep: on demand, the relay connection closed while idle; a
	// packet either way opens it again.
	StateAsleep = "asleep"
	// StateDisconnected: the relay connection was lost and is being
	// dialled again; Error says why.
	StateDisconnected = "disconnected"
	// StateStopping: Disconnect is taking the tunnel down.
	StateStopping = "stopping"
	// StateElsewhere: another process runs a network: `san_vpn up`, the
	// service, or another copy of the app.
	StateElsewhere = "elsewhere"
)

// Status is the connection now, for the Connect and Members screens.
type Status struct {
	State string `json:"state"`
	// Profile is the network that is up, or the current one when none is.
	Profile string `json:"profile"`
	// Error is the relay connection's last error while up, or why the
	// last Connect ended on its own.
	Error string `json:"error,omitempty"`
	// PID is the process that runs the network when State is elsewhere,
	// and Service the service's name when that process is the service.
	PID     int    `json:"pid,omitempty"`
	Service string `json:"service,omitempty"`
	// Name, Address, Network and Relay are the profile's: this machine's
	// member name, its address (10.77.0.2/24), the network and the relay.
	Name    string `json:"name"`
	Address string `json:"address"`
	Network string `json:"network"`
	Relay   string `json:"relay"`
	// Since is when the relay connection opened, AsleepSince when an
	// on-demand member fell asleep; RFC 3339, empty when not.
	Since       string `json:"since,omitempty"`
	AsleepSince string `json:"asleepSince,omitempty"`
	// IdleSeconds is the on-demand idle time; 0 stays connected.
	IdleSeconds int `json:"idleSeconds"`
	// Domain is what the members' names end in, and DNS where they are
	// answered (10.77.0.254); DNS is empty while names are off.
	Domain string `json:"domain"`
	DNS    string `json:"dns,omitempty"`
	// Members is this machine first, then the other members; empty while
	// nothing is up. Online counts the others connected to the relay.
	Members []Member `json:"members"`
	Online  int      `json:"online"`
	// RxBytes and TxBytes are the traffic with every member, each way.
	RxBytes uint64 `json:"rxBytes"`
	TxBytes uint64 `json:"txBytes"`
}

// Member is one member of the network that is up.
type Member struct {
	Name string `json:"name"`
	// FQDN is the member's name in the network's domain: office.vpn.
	FQDN string `json:"fqdn"`
	IP   string `json:"ip"`
	// Self is this machine.
	Self bool `json:"self"`
	// Online is the relay's word: it has a connection from the member now.
	// Asleep is an on-demand member that wakes when called.
	Online bool `json:"online"`
	Asleep bool `json:"asleep"`
	// LastHandshake is WireGuard's proof that the path works end to end;
	// RFC 3339, empty before the first.
	LastHandshake string `json:"lastHandshake,omitempty"`
	RxBytes       uint64 `json:"rxBytes"`
	TxBytes       uint64 `json:"txBytes"`
}

// run is a network this app brought up.
type run struct {
	profile string
	pdir    string
	cfg     *node.Config
	cancel  context.CancelFunc
	started chan struct{} // closed at the first status: the tunnel is up
	done    chan struct{} // closed once the runner returned

	// Under Core.mu.
	last      node.Status
	hasStatus bool
	stopping  bool
	domain    string // the domain SettingsFile holds
	err       error  // the runner's; read after done
}

// Connect brings profile's network up inside this process, as `san_vpn up`
// does, and keeps it up until Disconnect or Close. An empty profile means
// the current one. It returns once the tunnel is up, or after a while
// (Options.StartWait) with Status saying it is still starting; connecting to
// the relay goes on in the background. One network is up at a time: it
// refuses while another is up here, while `san_vpn up` runs (a fresh
// status.json written by another process), and while the profile's service,
// or any service on the app's interface, is active.
func (c *Core) Connect(profile string) error {
	r, err := c.start(profile)
	if err != nil || r == nil {
		return err
	}
	t := time.NewTimer(c.startWait)
	defer t.Stop()
	select {
	case <-r.started:
		return nil
	case <-r.done:
		if r.err != nil {
			return r.err
		}
		c.mu.Lock()
		stopped := r.stopping
		c.mu.Unlock()
		if stopped { // Disconnect came first
			return nil
		}
		return errors.New("the network went down as it came up")
	case <-t.C:
		return nil
	}
}

// start checks profile may come up and starts its runner; it returns a nil
// run when profile is up here already.
func (c *Core) start(profile string) (*run, error) {
	profile, err := c.profileOrCurrent(profile)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.run; r != nil {
		if r.profile == profile && !r.stopping {
			return nil, nil
		}
		return nil, fmt.Errorf("profile %q is up; disconnect it first, one network is up at a time", r.profile)
	}
	cfg, err := c.load(profile)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if !c.elevated() {
		return nil, errors.New("bringing a network up needs administrator rights: open San VPN as an administrator")
	}
	if o := c.elsewhere(); o != nil {
		if o.service != "" {
			return nil, fmt.Errorf("profile %q is up as a service (%s); stop it first with: san_vpn service stop%s", o.profile, o.service, profileArg(o.profile))
		}
		return nil, fmt.Errorf("san_vpn up is running on profile %q (pid %d); stop it first, one network is up at a time", o.profile, o.st.PID)
	}
	if err := c.serviceConflict(profile); err != nil {
		return nil, err
	}

	pdir := state.ProfileDir(c.dir, profile)
	s := loadSettings(pdir)
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{
		profile: profile,
		pdir:    pdir,
		cfg:     cfg,
		cancel:  cancel,
		started: make(chan struct{}),
		done:    make(chan struct{}),
		domain:  s.Domain,
	}
	c.run, c.lastErr = r, ""
	opts := member.Options{
		Dir:       pdir,
		Profile:   profile,
		Interface: osnet.DefaultName,
		MTU:       osnet.DefaultMTU,
		NoDNS:     s.NoDNS,
		OnStatus:  func(st node.Status) { c.onStatus(r, st) },
	}
	// The runner gets its own copy of the membership to work on.
	rc := *cfg
	go func() {
		err := c.runner(ctx, &rc, opts, c.log)
		cancel()
		c.mu.Lock()
		r.err = err
		if c.run == r {
			c.run = nil
			if err != nil {
				c.lastErr = err.Error()
			}
		}
		c.mu.Unlock()
		if err != nil {
			c.log.Error("the network went down", "profile", profile, "err", err)
		}
		close(r.done)
		c.changed()
	}()
	c.log.Info("connecting", "profile", profile, "name", cfg.Name, "relay", cfg.RelayURL)
	c.changed()
	return r, nil
}

// onStatus is member.Options.OnStatus for r.
func (c *Core) onStatus(r *run, st node.Status) {
	c.mu.Lock()
	if c.run != r { // a late status from a run that has ended
		c.mu.Unlock()
		return
	}
	first := !r.hasStatus
	r.last, r.hasStatus = st, true
	domain := st.Domain != "" && st.Domain != r.domain && wire.ValidDomain(st.Domain) == nil
	if domain {
		r.domain = st.Domain
	}
	c.mu.Unlock()
	if first {
		close(r.started)
	}
	if domain {
		// Kept for the Members screen while the network is down.
		s := loadSettings(r.pdir)
		s.Domain = st.Domain
		if err := state.Save(filepath.Join(r.pdir, SettingsFile), s); err != nil {
			c.log.Debug("save settings", "err", err)
		}
	}
	c.changed()
}

// Disconnect takes the network this app runs down, and waits until its
// tunnel, firewall rule and names are gone (at most Options.StopWait). Safe
// when nothing is up.
func (c *Core) Disconnect() error {
	c.mu.Lock()
	r := c.run
	if r != nil {
		r.stopping = true
	}
	c.mu.Unlock()
	if r == nil {
		return nil
	}
	r.cancel()
	c.changed()
	t := time.NewTimer(c.stopWait)
	defer t.Stop()
	select {
	case <-r.done:
		c.log.Info("disconnected", "profile", r.profile)
		return nil
	case <-t.C:
		return errors.New("the network is still going down; try again in a moment")
	}
}

// Close ends the app's part: it takes the network down. The window calls it
// as the app quits, so closing the window ends the tunnel.
func (c *Core) Close() error { return c.Disconnect() }

// runningHere is the profile this app runs, or "".
func (c *Core) runningHere() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run == nil {
		return ""
	}
	return c.run.profile
}

// Status reports the connection now: the network this app runs, else one
// another process runs, else the current profile, stopped.
func (c *Core) Status() Status {
	c.mu.Lock()
	r, lastErr := c.run, c.lastErr
	var v Status
	if r != nil {
		st := r.last
		if !r.hasStatus {
			st = node.Status{Name: r.cfg.Name, IP: r.cfg.IP, Network: r.cfg.Network, Relay: r.cfg.RelayURL, Idle: time.Duration(r.cfg.Idle)}
		}
		v = view(st, r.domain, r.hasStatus)
		v.Profile = r.profile
		switch {
		case r.stopping:
			v.State = StateStopping
		case !r.hasStatus:
			v.State = StateStarting
		}
	}
	c.mu.Unlock()
	if r != nil {
		return v
	}

	if o := c.elsewhere(); o != nil {
		v = view(o.st, loadSettings(state.ProfileDir(c.dir, o.profile)).Domain, true)
		v.State, v.Profile, v.PID, v.Service = StateElsewhere, o.profile, o.st.PID, o.service
		return v
	}
	v = Status{State: StateStopped, Error: lastErr, Members: []Member{}}
	cur, err := state.CurrentProfile(c.dir)
	if err != nil {
		return v
	}
	v.Profile = cur
	pdir := state.ProfileDir(c.dir, cur)
	var cfg node.Config
	if state.Load(filepath.Join(pdir, state.NodeFile), &cfg) == nil {
		v.Name, v.Address, v.Network, v.Relay = cfg.Name, cfg.Prefix().String(), cfg.Network.String(), cfg.RelayURL
		v.IdleSeconds = int(time.Duration(cfg.Idle) / time.Second)
		v.Domain = loadSettings(pdir).domain()
	}
	return v
}

// view turns a node's status into Status. known is the domain SettingsFile
// holds; withMembers lists the members, which only a running node knows.
func view(st node.Status, known string, withMembers bool) Status {
	v := Status{
		Name:        st.Name,
		Address:     netipPrefix(st),
		Network:     st.Network.String(),
		Relay:       st.Relay,
		Error:       st.LastError,
		IdleSeconds: int(st.Idle / time.Second),
		Domain:      st.Domain,
		Members:     []Member{},
	}
	if v.Domain == "" {
		v.Domain = settings{Domain: known}.domain()
	}
	if st.DNS.IsValid() {
		v.DNS = st.DNS.String()
	}
	switch {
	case st.Asleep:
		v.State, v.AsleepSince = StateAsleep, stamp(st.AsleepSince)
	case st.Connected:
		v.State, v.Since = StateConnected, stamp(st.Since)
	case st.LastError != "":
		v.State = StateDisconnected
	default:
		v.State = StateConnecting
	}
	if !withMembers {
		return v
	}
	v.Members = append(v.Members, Member{Name: st.Name, FQDN: st.Name + "." + v.Domain, IP: addr(st.IP), Self: true, Online: st.Connected})
	for _, p := range st.Peers {
		v.Members = append(v.Members, Member{
			Name: p.Name, FQDN: p.Name + "." + v.Domain, IP: addr(p.IP), Online: p.Online, Asleep: p.Asleep,
			LastHandshake: stamp(p.LastHandshake), RxBytes: p.RxBytes, TxBytes: p.TxBytes,
		})
		if p.Online {
			v.Online++
		}
		v.RxBytes += p.RxBytes
		v.TxBytes += p.TxBytes
	}
	return v
}

// Watch calls emit with the status at once and again each time it changes,
// until ctx ends. It notices this app's own changes at once, and looks every
// interval for those of other processes (`san_vpn up` starting or
// stopping, a profile switched in a terminal).
func (c *Core) Watch(ctx context.Context, every time.Duration, emit func(Status)) {
	t := time.NewTicker(every)
	defer t.Stop()
	var last []byte
	for {
		ch := c.changes()
		st := c.Status()
		if b, _ := json.Marshal(st); !bytes.Equal(b, last) {
			last = b
			emit(st)
		}
		select {
		case <-ctx.Done():
			return
		case <-ch:
		case <-t.C:
		}
	}
}

// other is a network another process runs.
type other struct {
	profile string
	st      node.Status
	service string // the service's name, when the service runs it
}

// elsewhere finds a network another process runs: `san_vpn up` (or another
// copy of the app) on one of the profiles, or a service, whose fresh
// status.json lives in its own folder.
func (c *Core) elsewhere() *other {
	names, _ := state.Profiles(c.dir)
	for _, name := range names {
		if st, ok := member.Status(state.ProfileDir(c.dir, name)); ok && st.PID != c.pid {
			return &other{profile: name, st: st}
		}
	}
	for _, name := range c.serviceFolders() {
		if st, ok := member.Status(filepath.Join(c.dir, name)); ok {
			return &other{profile: name, st: st, service: ServiceName(name)}
		}
	}
	return nil
}

// serviceFile marks a service's folder; cmd/san_vpn/service.go writes it.
const serviceFile = "service.json"

// serviceFolders lists the profiles that have a service folder. On Windows
// they sit in the node directory itself (C:\ProgramData\san_vpn\<profile>),
// beside profiles/.
func (c *Core) serviceFolders() []string {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || state.ValidProfile(e.Name()) != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.dir, e.Name(), serviceFile)); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

// serviceConflict refuses profile while a service holds its key or the
// app's interface, as `san_vpn up` refuses: two tunnels with one key, or on
// one interface, fight.
func (c *Core) serviceConflict(profile string) error {
	if active, err := c.svcActive(ServiceName(profile)); err == nil && active {
		return fmt.Errorf("profile %q already runs as a service; stop it first with: san_vpn service stop%s", profile, profileArg(profile))
	}
	for _, other := range c.serviceFolders() {
		var sc struct {
			Interface string `json:"interface"`
		}
		if other == profile || state.Load(filepath.Join(c.dir, other, serviceFile), &sc) != nil || sc.Interface != osnet.DefaultName {
			continue
		}
		if active, err := c.svcActive(ServiceName(other)); err == nil && active {
			return fmt.Errorf("interface %s is in use by the service of profile %q; stop it first with: san_vpn service stop --profile %s", osnet.DefaultName, other, other)
		}
	}
	return nil
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func netipPrefix(st node.Status) string {
	if !st.IP.IsValid() {
		return ""
	}
	cfg := node.Config{IP: st.IP, Network: st.Network}
	return cfg.Prefix().String()
}

func addr(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}
