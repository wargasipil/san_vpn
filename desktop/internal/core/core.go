// Package core is what the San VPN desktop app does, without the window: the
// networks this machine joined (the CLI's profiles), joining and leaving
// them, bringing one up inside the app's own process, its live status, and
// the settings and checks of the Settings screen. The Wails service in the
// desktop module's main package hands these methods to the frontend.
//
// The app and the CLI (`san_vpn`) share one node directory,
// C:\ProgramData\san_vpn, and its files: node.json and status.json per
// profile, and profile.json for the current one. A network joined in one
// shows in the other, and one tunnel runs at a time: the app writes the same
// status.json as `san_vpn up`, so each refuses while the other runs.
package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wargasipil/san_vpn/internal/invite"
	"github.com/wargasipil/san_vpn/internal/member"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/update"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// SettingsFile holds the app's own settings for a profile, beside its
// node.json. The CLI does not read it.
const SettingsFile = "desktop.json"

// MinIdleSeconds is the shortest on-demand idle time, as `up --idle` has
// it: a shorter one would close and reopen the connection around every
// pause in a session.
const MinIdleSeconds = 30

// Runner brings a membership up and keeps it there until ctx ends, as
// member.Run does. Tests pass a fake that needs no administrator.
type Runner func(ctx context.Context, cfg *node.Config, o member.Options, log *slog.Logger) error

// Options are the pieces a Core works with. The zero value is the real
// machine; tests replace each piece.
type Options struct {
	// Dir is the node directory. Empty means state.NodeDir(), the one the
	// CLI uses, where joining needs an administrator.
	Dir string
	// Version is the app's version, as the release was tagged.
	Version string
	// Run brings a membership up; nil means member.Run.
	Run Runner
	// HTTP reaches relays and GitHub; nil means a client with a timeout.
	HTTP *http.Client
	// ServiceActive says whether the operating system's service of that
	// name holds a tunnel; nil means the real check on Windows, and none
	// elsewhere.
	ServiceActive func(name string) (bool, error)
	// Elevated says whether this process runs as an administrator; nil
	// means osnet.Elevated.
	Elevated func() bool
	// Releases is the repository updates come from; empty means
	// update.Base.
	Releases string
	// PID is this process's id, as status.json records it; zero means
	// os.Getpid().
	PID int
	// Log gets the tunnel's log besides Logs; nil keeps Logs only.
	Log slog.Handler
	// StartWait bounds how long Connect waits for the tunnel to come up
	// before it returns; zero means 20 seconds.
	StartWait time.Duration
	// StopWait bounds how long Disconnect waits for the tunnel to come
	// down; zero means 15 seconds.
	StopWait time.Duration
}

// Core is the app's backend. Its methods are safe to call at once from
// several goroutines.
type Core struct {
	dir        string
	defaultDir bool
	version    string
	runner     Runner
	http       *http.Client
	svcActive  func(string) (bool, error)
	elevated   func() bool
	releases   string
	pid        int
	logs       *ring
	log        *slog.Logger
	startWait  time.Duration
	stopWait   time.Duration

	mu      sync.Mutex
	run     *run   // the tunnel this app runs, nil when none
	lastErr string // why the last run ended on its own

	nmu    sync.Mutex
	notify chan struct{} // closed and replaced on every change
}

// New makes a Core.
func New(o Options) *Core {
	c := &Core{
		dir:       o.Dir,
		version:   o.Version,
		runner:    o.Run,
		http:      o.HTTP,
		svcActive: o.ServiceActive,
		elevated:  o.Elevated,
		releases:  o.Releases,
		pid:       o.PID,
		logs:      newRing(200),
		startWait: o.StartWait,
		stopWait:  o.StopWait,
		notify:    make(chan struct{}),
	}
	if c.dir == "" {
		c.dir, c.defaultDir = state.NodeDir(), true
	}
	if c.version == "" {
		c.version = "dev"
	}
	if c.runner == nil {
		c.runner = member.Run
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: time.Minute}
	}
	if c.svcActive == nil {
		c.svcActive = serviceActive
	}
	if c.elevated == nil {
		c.elevated = osnet.Elevated
	}
	if c.releases == "" {
		c.releases = update.Base
	}
	if c.pid == 0 {
		c.pid = os.Getpid()
	}
	if c.startWait == 0 {
		c.startWait = 20 * time.Second
	}
	if c.stopWait == 0 {
		c.stopWait = 15 * time.Second
	}
	c.log = slog.New(&ringHandler{r: c.logs, next: o.Log})
	return c
}

// Info is what the app says about itself.
type Info struct {
	Version string `json:"version"`
	// Elevated is whether the app runs as an administrator, which bringing
	// a network up needs.
	Elevated bool `json:"elevated"`
	// StateDir is the node directory it shares with the CLI.
	StateDir string `json:"stateDir"`
}

// Info reports the app's version, rights and node directory.
func (c *Core) Info() Info {
	return Info{Version: c.version, Elevated: c.elevated(), StateDir: c.dir}
}

// Network is one of this machine's memberships: a profile, as `san_vpn
// profile list` shows it.
type Network struct {
	Profile string `json:"profile"`
	// Name is this machine's member name in the network.
	Name string `json:"name"`
	// Address is this machine's address with the network's length:
	// 10.77.0.2/24.
	Address string `json:"address"`
	Network string `json:"network"`
	Relay   string `json:"relay"`
	// Domain is what the members' names end in (office.vpn): the one the
	// relay last sent, else the default.
	Domain string `json:"domain"`
	// Current is the profile Connect and `san_vpn up` bring up when none
	// is named.
	Current bool `json:"current"`
	// Running is whether it is up now, in this app or in another process
	// (`san_vpn up`, the service); Here says it is this app.
	Running bool `json:"running"`
	Here    bool `json:"here"`
	// IdleSeconds is the on-demand idle time; 0 stays connected.
	IdleSeconds int `json:"idleSeconds"`
	// Names is whether the members' names (office.vpn) resolve while up.
	Names bool `json:"names"`
}

// Networks lists this machine's networks: the default profile first, then
// the others by name.
func (c *Core) Networks() ([]Network, error) {
	names, err := state.Profiles(c.dir)
	if err != nil {
		return nil, err
	}
	cur, err := state.CurrentProfile(c.dir)
	if err != nil {
		return nil, err
	}
	here := c.runningHere()
	other := c.elsewhere()
	out := []Network{}
	for _, name := range names {
		n, err := c.network(name, cur, here)
		if err != nil {
			return nil, err
		}
		if other != nil && other.profile == name {
			n.Running = true
		}
		out = append(out, n)
	}
	return out, nil
}

// network is profile name's entry, with cur the current profile and here
// the one this app runs.
func (c *Core) network(name, cur, here string) (Network, error) {
	pdir := state.ProfileDir(c.dir, name)
	var cfg node.Config
	if err := state.Load(filepath.Join(pdir, state.NodeFile), &cfg); err != nil {
		return Network{}, err
	}
	s := loadSettings(pdir)
	return Network{
		Profile:     name,
		Name:        cfg.Name,
		Address:     cfg.Prefix().String(),
		Network:     cfg.Network.String(),
		Relay:       cfg.RelayURL,
		Domain:      s.domain(),
		Current:     name == cur,
		Running:     name == here,
		Here:        name == here,
		IdleSeconds: int(time.Duration(cfg.Idle) / time.Second),
		Names:       !s.NoDNS,
	}, nil
}

// Use makes profile the one Connect and `san_vpn up` bring up when none is
// named, as `san_vpn profile use` does. A network already up stays up.
func (c *Core) Use(profile string) error {
	if _, err := c.load(profile); err != nil {
		return err
	}
	if err := state.SetCurrentProfile(c.dir, profile); err != nil {
		return err
	}
	c.changed()
	return nil
}

// Join trades an invite (the "sanvpn1_..." text) for membership of its
// network and keeps it as profile, as `san_vpn join --profile` does. An
// empty profile means the current one. A profile that already holds a
// membership is refused; leave it first. The first network this machine
// joins becomes the current one, whatever its profile is called.
func (c *Core) Join(ctx context.Context, inviteText, profile string) (Network, error) {
	inv, err := invite.Decode(inviteText)
	if err != nil {
		return Network{}, err
	}
	if profile == "" {
		if profile, err = state.CurrentProfile(c.dir); err != nil {
			return Network{}, err
		}
	}
	if err := state.ValidProfile(profile); err != nil {
		return Network{}, err
	}
	if c.defaultDir && !c.elevated() {
		return Network{}, errors.New("joining needs administrator rights: open San VPN as an administrator")
	}
	var existing node.Config
	if err := state.Load(filepath.Join(state.ProfileDir(c.dir, profile), state.NodeFile), &existing); err == nil {
		return Network{}, fmt.Errorf("profile %q already joined as %q (%s); leave it first, or join under another profile name", profile, existing.Name, existing.IP)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Network{}, err
	}

	jctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := node.Join(jctx, inv, nil, c.http)
	if err != nil {
		return Network{}, err
	}
	// Locked to administrators when elevated, as `join` does.
	if err := state.SaveJoined(c.dir, profile, cfg, c.elevated()); err != nil {
		return Network{}, err
	}
	c.log.Info("joined", "profile", profile, "name", cfg.Name, "address", cfg.Prefix())
	c.changed()
	cur, _ := state.CurrentProfile(c.dir)
	return c.network(profile, cur, c.runningHere())
}

// Leave forgets this machine's membership of profile: it takes the network
// down first when this app runs it, then deletes its node.json, status.json
// and the app's settings, and a profile other than default loses its
// folder. When it was the current profile, the next joined one becomes
// current. It refuses while `san_vpn up` or the profile's service runs it.
//
// The relay is not told: it keeps listing this machine until its owner runs
// `san_vpn relay remove <name>`, and joining again needs a new invite.
func (c *Core) Leave(profile string) error {
	if profile == "" {
		var err error
		if profile, err = state.CurrentProfile(c.dir); err != nil {
			return err
		}
	}
	if _, err := c.load(profile); err != nil {
		return err
	}
	pdir := state.ProfileDir(c.dir, profile)
	if st, ok := member.Status(pdir); ok && st.PID != c.pid {
		return fmt.Errorf("san_vpn up is running on profile %q (pid %d); stop it first", profile, st.PID)
	}
	if active, _ := c.svcActive(ServiceName(profile)); active {
		return fmt.Errorf("profile %q runs as a service; remove it first with: san_vpn service uninstall%s", profile, profileArg(profile))
	}
	if c.runningHere() == profile {
		if err := c.Disconnect(); err != nil {
			return err
		}
	}

	if profile == state.DefaultProfile {
		// The default profile is the node directory itself, which holds
		// the other profiles too: remove its files only.
		for _, f := range []string{state.NodeFile, state.StatusFile, SettingsFile} {
			if err := os.Remove(filepath.Join(pdir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	} else if err := os.RemoveAll(pdir); err != nil {
		return err
	}

	if cur, err := state.CurrentProfile(c.dir); err == nil && cur == profile {
		names, err := state.Profiles(c.dir)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			err = state.SetCurrentProfile(c.dir, names[0])
		} else {
			err = os.Remove(filepath.Join(c.dir, state.ProfileFile))
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	c.log.Info("left the network", "profile", profile)
	c.changed()
	return nil
}

// SetIdle makes profile's network on demand: after seconds with no traffic
// the relay connection closes, and it opens again when this machine sends
// or another member calls. 0 stays connected; otherwise at least
// MinIdleSeconds. It is kept in node.json, as `san_vpn up --idle` keeps it,
// so the CLI uses it too, and applies at the next Connect. An empty profile
// means the current one.
func (c *Core) SetIdle(profile string, seconds int) error {
	if seconds < 0 || (seconds > 0 && seconds < MinIdleSeconds) {
		return fmt.Errorf("idle %d s: at least %d s, or 0 to stay connected", seconds, MinIdleSeconds)
	}
	profile, err := c.profileOrCurrent(profile)
	if err != nil {
		return err
	}
	cfg, err := c.load(profile)
	if err != nil {
		return err
	}
	cfg.Idle = node.Duration(time.Duration(seconds) * time.Second)
	if err := state.Save(filepath.Join(state.ProfileDir(c.dir, profile), state.NodeFile), cfg); err != nil {
		return err
	}
	c.changed()
	return nil
}

// SetNames turns the members' names (office.vpn) on or off for profile's
// network, as `san_vpn up --no-dns` does. It is the app's own setting, kept
// in SettingsFile, and applies at the next Connect. An empty profile means
// the current one.
func (c *Core) SetNames(profile string, on bool) error {
	profile, err := c.profileOrCurrent(profile)
	if err != nil {
		return err
	}
	if _, err := c.load(profile); err != nil {
		return err
	}
	pdir := state.ProfileDir(c.dir, profile)
	s := loadSettings(pdir)
	s.NoDNS = !on
	if err := state.Save(filepath.Join(pdir, SettingsFile), s); err != nil {
		return err
	}
	c.changed()
	return nil
}

// PingRelay measures the round trip to profile's relay in milliseconds, the
// way the Android app does: it times the second of two requests to the
// relay's front page, so the time is one round trip and not the TCP and TLS
// handshakes of the first. It works whether the network is up or not, and
// does not wake an on-demand member. An empty profile means the one this
// app runs, else the current one.
func (c *Core) PingRelay(ctx context.Context, profile string) (int, error) {
	if profile == "" {
		profile = c.runningHere()
	}
	profile, err := c.profileOrCurrent(profile)
	if err != nil {
		return 0, err
	}
	cfg, err := c.load(profile)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := strings.TrimRight(cfg.RelayURL, "/") + "/"
	get := func() (time.Duration, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set(wire.SkipAntiPhishingHeader, "true")
		for k, v := range cfg.Headers {
			req.Header.Set(k, v)
		}
		start := time.Now()
		resp, err := c.http.Do(req)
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

// Update is what CheckUpdate found.
type Update struct {
	// Current is this app's version; Latest is the newest release's tag.
	Current string `json:"current"`
	Latest  string `json:"latest"`
	// Newer says Latest is newer than Current. Local says Current is a
	// local build, which is not compared.
	Newer bool `json:"newer"`
	Local bool `json:"local"`
	// URL is the latest release's page, for the user to download from.
	URL string `json:"url"`
}

// CheckUpdate asks GitHub for the latest release, the way `san_vpn update
// --check` does, and compares it with this version. It only reports: the
// app never replaces itself.
func (c *Core) CheckUpdate(ctx context.Context) (Update, error) {
	rc := &update.Client{Base: c.releases, HTTP: c.http}
	tag, err := rc.Latest(ctx)
	if err != nil {
		return Update{}, err
	}
	newer, comparable := update.Newer(c.version, tag)
	return Update{
		Current: c.version,
		Latest:  tag,
		Newer:   newer,
		Local:   !comparable,
		URL:     c.releases + "/releases/tag/" + url.PathEscape(tag),
	}, nil
}

// Logs returns the app's recent log lines, oldest first.
func (c *Core) Logs() []string { return c.logs.lines() }

// load reads profile's membership, saying what to do when it has none.
func (c *Core) load(profile string) (*node.Config, error) {
	if err := state.ValidProfile(profile); err != nil {
		return nil, err
	}
	var cfg node.Config
	err := state.Load(filepath.Join(state.ProfileDir(c.dir, profile), state.NodeFile), &cfg)
	if errors.Is(err, os.ErrNotExist) {
		if names, _ := state.Profiles(c.dir); len(names) == 0 {
			return nil, errors.New("this machine has not joined a network yet; join one with an invite first")
		}
		return nil, fmt.Errorf("profile %q has not joined a network", profile)
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Core) profileOrCurrent(profile string) (string, error) {
	if profile != "" {
		return profile, nil
	}
	return state.CurrentProfile(c.dir)
}

// changed tells every Watch that something the app shows may have changed.
func (c *Core) changed() {
	c.nmu.Lock()
	close(c.notify)
	c.notify = make(chan struct{})
	c.nmu.Unlock()
}

// changes is closed at the next change.
func (c *Core) changes() <-chan struct{} {
	c.nmu.Lock()
	defer c.nmu.Unlock()
	return c.notify
}

// settings is SettingsFile.
type settings struct {
	// NoDNS turns the members' names off, as `up --no-dns` does.
	NoDNS bool `json:"no_dns,omitempty"`
	// Domain is the members' domain the relay last sent, kept for the
	// Members screen while the network is down.
	Domain string `json:"domain,omitempty"`
}

// loadSettings reads pdir's SettingsFile; a missing or broken file is the
// defaults.
func loadSettings(pdir string) settings {
	var s settings
	_ = state.Load(filepath.Join(pdir, SettingsFile), &s)
	return s
}

func (s settings) domain() string {
	if s.Domain != "" {
		return s.Domain
	}
	return wire.DefaultDomain
}

func profileArg(profile string) string {
	if profile == state.DefaultProfile {
		return ""
	}
	return " --profile " + profile
}
