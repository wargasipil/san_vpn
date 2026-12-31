package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wargasipil/san_vpn/internal/invite"
	"github.com/wargasipil/san_vpn/internal/member"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/relay"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// These tests run unelevated in a temporary node directory. A fake runner
// stands in for member.Run: it writes status.json and reports a status the
// way member.Run does, without a tunnel. Joining talks to a real relay on
// 127.0.0.1.

// fakeRunner is a Runner that records how it was called.
type fakeRunner struct {
	mu    sync.Mutex
	calls []member.Options
	cfgs  []node.Config
	fail  error
	ended atomic.Int64
}

func (f *fakeRunner) run(ctx context.Context, cfg *node.Config, o member.Options, _ *slog.Logger) error {
	f.mu.Lock()
	f.calls = append(f.calls, o)
	f.cfgs = append(f.cfgs, *cfg)
	fail := f.fail
	f.mu.Unlock()
	if fail != nil {
		return fail
	}
	path := filepath.Join(o.Dir, state.StatusFile)
	st := node.Status{
		Updated: time.Now(), PID: os.Getpid(), Name: cfg.Name, IP: cfg.IP, Network: cfg.Network, Relay: cfg.RelayURL,
		Connected: true, Since: time.Now(), Domain: "corp", DNS: netip.MustParseAddr("10.77.0.254"),
		Peers: []node.PeerStatus{
			{Name: "office", IP: netip.MustParseAddr("10.77.0.1"), Online: true, RxBytes: 10, TxBytes: 20},
			{Name: "laptop", IP: netip.MustParseAddr("10.77.0.3"), Asleep: true},
		},
	}
	if err := state.Save(path, st); err != nil {
		return err
	}
	o.OnStatus(st)
	<-ctx.Done()
	_ = os.Remove(path)
	f.ended.Add(1)
	return nil
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRunner) call(i int) (member.Options, node.Config) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[i], f.cfgs[i]
}

// fakeServices is ServiceActive over a set of active service names.
type fakeServices struct {
	mu     sync.Mutex
	active map[string]bool
}

func (s *fakeServices) set(name string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active[name] = on
}

func (s *fakeServices) check(name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active[name], nil
}

type fixture struct {
	*Core
	dir  string
	run  *fakeRunner
	svcs *fakeServices
}

func newFixture(t *testing.T, o Options) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir(), run: &fakeRunner{}, svcs: &fakeServices{active: map[string]bool{}}}
	o.Dir = f.dir
	if o.Run == nil {
		o.Run = f.run.run
	}
	o.ServiceActive = f.svcs.check
	if o.Elevated == nil {
		o.Elevated = func() bool { return true }
	}
	if o.StopWait == 0 {
		o.StopWait = 5 * time.Second
	}
	f.Core = New(o)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// join makes profile a membership with the given address, as `join` would
// have left it.
func (f *fixture) join(t *testing.T, profile, name, ip string) node.Config {
	t.Helper()
	priv, err := wire.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	relayKey, err := wire.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := node.Config{
		Name: name, PrivateKey: priv, IP: netip.MustParseAddr(ip), Network: netip.MustParsePrefix("10.77.0.0/24"),
		RelayURL: "https://" + profile + ".relay.test", RelayKey: relayKey.Public(),
	}
	if err := state.SaveJoined(f.dir, profile, cfg, false); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// upElsewhere writes profile's status.json as another process's running
// `up` would, updated at updated.
func (f *fixture) upElsewhere(t *testing.T, profile string, updated time.Time, pid int) {
	t.Helper()
	st := node.Status{Updated: updated, PID: pid, Name: "other", Connected: true}
	if err := state.Save(filepath.Join(state.ProfileDir(f.dir, profile), state.StatusFile), st); err != nil {
		t.Fatal(err)
	}
}

func current(t *testing.T, dir string) string {
	t.Helper()
	cur, err := state.CurrentProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func profiles(t *testing.T, c *Core) []string {
	t.Helper()
	ns, err := c.Networks()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		mark := ""
		if n.Current {
			mark = "*"
		}
		out = append(out, mark+n.Profile)
	}
	return out
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ------------------------------------------------------------- networks ---

func TestNetworksAndUse(t *testing.T) {
	f := newFixture(t, Options{})
	if ns, err := f.Networks(); err != nil || len(ns) != 0 {
		t.Fatalf("fresh machine: %v, %v; want no networks", ns, err)
	}
	f.join(t, "office", "home", "10.77.0.2")
	f.join(t, state.DefaultProfile, "home", "10.77.0.5")
	f.join(t, "lab", "home", "10.77.0.9")

	ns, err := f.Networks()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "default lab *office" {
		t.Fatalf("networks %q, want default first, then by name, office current (it joined first)", got)
	}
	n := ns[2]
	if n.Name != "home" || n.Address != "10.77.0.2/24" || n.Network != "10.77.0.0/24" || n.Relay != "https://office.relay.test" ||
		n.Domain != "vpn" || !n.Names || n.IdleSeconds != 0 || n.Running || n.Here {
		t.Fatalf("office: %+v", n)
	}

	if err := f.Use("lab"); err != nil {
		t.Fatal(err)
	}
	if got := current(t, f.dir); got != "lab" {
		t.Fatalf("current %q after Use(lab)", got)
	}
	if err := f.Use("nope"); err == nil || !strings.Contains(err.Error(), `profile "nope" has not joined`) {
		t.Fatalf("Use(nope): %v", err)
	}
	if err := f.Use("Bad Name"); err == nil {
		t.Fatal("Use took an invalid profile name")
	}
	if got := current(t, f.dir); got != "lab" {
		t.Fatalf("a refused Use moved current to %q", got)
	}
}

// ----------------------------------------------------------------- join ---

type testRelay struct {
	store state.Store
	url   string
}

func startRelay(t *testing.T) *testRelay {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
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

// invite is the text of a new invite for member name.
func (r *testRelay) invite(t *testing.T, name string) string {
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
	text, err := invite.Encode(invite.Invite{URL: r.url, RelayKey: st.PrivateKey.Public(), ID: inv.ID, Secret: inv.Secret, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestJoin(t *testing.T) {
	ctx := context.Background()
	tunnel, cloud := startRelay(t), startRelay(t)
	// Unelevated, as `join --state` would be: the folders stay owner-only,
	// not locked to administrators, so the test can read them back.
	f := newFixture(t, Options{Elevated: func() bool { return false }})

	// The first network becomes current, whatever its profile is called.
	n, err := f.Join(ctx, "  "+cloud.invite(t, "home")+"\n", "cloudrun")
	if err != nil {
		t.Fatal(err)
	}
	if n.Profile != "cloudrun" || n.Name != "home" || n.Address != "10.77.0.1/24" || n.Relay != cloud.url || !n.Current {
		t.Fatalf("joined %+v", n)
	}
	var cfg node.Config
	if err := state.Load(filepath.Join(f.dir, "profiles", "cloudrun", state.NodeFile), &cfg); err != nil {
		t.Fatalf("node.json: %v", err)
	}
	if cfg.Validate() != nil || cfg.Name != "home" {
		t.Fatalf("node.json holds %+v", cfg)
	}

	// The next ones do not.
	if _, err := f.Join(ctx, tunnel.invite(t, "spare"), ""); err == nil || !strings.Contains(err.Error(), `profile "cloudrun" already joined as "home"`) {
		t.Fatalf("joined over the current profile: %v", err)
	}
	if _, err := f.Join(ctx, tunnel.invite(t, "home"), "tunnel"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "*cloudrun tunnel" {
		t.Fatalf("networks %q, want cloudrun still current", got)
	}

	// Refusals change nothing.
	if _, err := f.Join(ctx, "sanvpn1_junk", "lab"); err == nil {
		t.Fatal("joined with junk")
	}
	if _, err := f.Join(ctx, tunnel.invite(t, "x"), "Bad Name"); err == nil {
		t.Fatal("joined under an invalid profile name")
	}
	used := tunnel.invite(t, "lab")
	if _, err := f.Join(ctx, used, "lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Join(ctx, used, "lab2"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("an invite worked twice: %v", err)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "*cloudrun lab tunnel" {
		t.Fatalf("networks %q after the refusals", got)
	}
}

func TestJoinDefaultDirNeedsAdmin(t *testing.T) {
	c := New(Options{Elevated: func() bool { return false }, Run: (&fakeRunner{}).run})
	_, err := c.Join(context.Background(), startRelay(t).invite(t, "home"), "nowhere")
	if err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("joined in %s unelevated: %v", state.NodeDir(), err)
	}
}

// ---------------------------------------------------------------- leave ---

func TestLeave(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	f.join(t, "office", "home", "10.77.0.3")
	f.join(t, "lab", "home", "10.77.0.4")
	if err := f.SetNames("office", false); err != nil {
		t.Fatal(err)
	}
	if err := f.Use("office"); err != nil {
		t.Fatal(err)
	}

	// Leaving the current profile moves current to the first one left.
	if err := f.Leave("office"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "profiles", "office")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("office's folder is still there: %v", err)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "*default lab" {
		t.Fatalf("networks %q, want default current", got)
	}

	// The default profile is the node directory: only its files go.
	if err := f.SetNames(state.DefaultProfile, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Leave(""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{state.NodeFile, SettingsFile} {
		if _, err := os.Stat(filepath.Join(f.dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is still there: %v", name, err)
		}
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "*lab" {
		t.Fatalf("networks %q, want lab current", got)
	}

	// Leaving a profile that is not current keeps current.
	f.join(t, "office", "home", "10.77.0.3")
	if err := f.Leave("office"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "*lab" {
		t.Fatalf("networks %q, want lab still current", got)
	}

	// The last one: back to a fresh machine.
	if err := f.Leave("lab"); err != nil {
		t.Fatal(err)
	}
	if ns, _ := f.Networks(); len(ns) != 0 {
		t.Fatalf("networks left: %+v", ns)
	}
	if _, err := os.Stat(filepath.Join(f.dir, state.ProfileFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s is still there: %v", state.ProfileFile, err)
	}
	if err := f.Leave("lab"); err == nil || !strings.Contains(err.Error(), "not joined a network yet") {
		t.Fatalf("left a network twice: %v", err)
	}
}

func TestLeaveRefusesWhileUpElsewhere(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, "office", "home", "10.77.0.3")
	f.upElsewhere(t, "office", time.Now(), os.Getpid()+1)
	if err := f.Leave("office"); err == nil || !strings.Contains(err.Error(), "san_vpn up is running") {
		t.Fatalf("left a network another process runs: %v", err)
	}
	f.upElsewhere(t, "office", time.Now().Add(-time.Minute), os.Getpid()+1) // it crashed
	f.svcs.set("san_vpn-office", true)
	if err := f.Leave("office"); err == nil || !strings.Contains(err.Error(), "san_vpn service uninstall --profile office") {
		t.Fatalf("left a network its service runs: %v", err)
	}
	f.svcs.set("san_vpn-office", false)
	if err := f.Leave("office"); err != nil {
		t.Fatal(err)
	}
}

func TestLeaveDisconnectsFirst(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, "office", "home", "10.77.0.3")
	if err := f.Connect("office"); err != nil {
		t.Fatal(err)
	}
	if err := f.Leave("office"); err != nil {
		t.Fatal(err)
	}
	if f.run.ended.Load() != 1 {
		t.Fatal("Leave did not take the network down")
	}
	if st := f.Status(); st.State != StateStopped {
		t.Fatalf("state %q after leaving", st.State)
	}
}

// -------------------------------------------------------------- connect ---

func TestConnectDisconnect(t *testing.T) {
	f := newFixture(t, Options{})
	cfg := f.join(t, "office", "home", "10.77.0.3")
	f.join(t, "lab", "home", "10.77.0.4")

	if st := f.Status(); st.State != StateStopped || st.Profile != "office" || st.Address != "10.77.0.3/24" || len(st.Members) != 0 {
		t.Fatalf("before: %+v", st)
	}
	if err := f.Connect(""); err != nil {
		t.Fatal(err)
	}
	o, got := f.run.call(0)
	if o.Dir != state.ProfileDir(f.dir, "office") || o.Profile != "office" || o.NoDNS || o.Interface == "" || o.MTU == 0 || o.OnStatus == nil {
		t.Fatalf("runner options %+v", o)
	}
	if got.PrivateKey != cfg.PrivateKey || got.Name != "home" {
		t.Fatalf("runner got %+v", got)
	}

	st := f.Status()
	if st.State != StateConnected || st.Profile != "office" || st.Domain != "corp" || st.DNS != "10.77.0.254" || st.Online != 1 || st.RxBytes != 10 || st.TxBytes != 20 {
		t.Fatalf("connected: %+v", st)
	}
	if len(st.Members) != 3 || !st.Members[0].Self || st.Members[0].FQDN != "home.corp" || st.Members[1].FQDN != "office.corp" ||
		st.Members[1].IP != "10.77.0.1" || !st.Members[1].Online || !st.Members[2].Asleep {
		t.Fatalf("members: %+v", st.Members)
	}
	if got := strings.Join(profiles(t, f.Core), " "); got != "lab *office" {
		t.Fatalf("networks %q", got)
	}
	if ns, _ := f.Networks(); !ns[1].Running || !ns[1].Here || ns[0].Running {
		t.Fatalf("networks %+v", ns)
	}

	// Once is enough; a second network waits.
	if err := f.Connect("office"); err != nil {
		t.Fatal(err)
	}
	if err := f.Connect("lab"); err == nil || !strings.Contains(err.Error(), "disconnect it first") {
		t.Fatalf("a second network came up: %v", err)
	}
	if n := f.run.count(); n != 1 {
		t.Fatalf("runner started %d times", n)
	}

	if err := f.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if f.run.ended.Load() != 1 {
		t.Fatal("the runner is still running")
	}
	if _, err := os.Stat(filepath.Join(o.Dir, state.StatusFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status.json left behind: %v", err)
	}
	if st := f.Status(); st.State != StateStopped || st.Error != "" || st.Domain != "corp" {
		t.Fatalf("after: %+v", st)
	}
	if err := f.Disconnect(); err != nil {
		t.Fatalf("a second Disconnect: %v", err)
	}

	// Another network now, and Close takes it down.
	if err := f.Connect("lab"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if f.run.ended.Load() != 2 {
		t.Fatal("Close left the network up")
	}
}

func TestConnectRefusesWhileUpElsewhere(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	f.join(t, "office", "home", "10.77.0.3")

	// `san_vpn up` runs the other profile: its status.json is fresh.
	f.upElsewhere(t, "office", time.Now(), os.Getpid()+1)
	err := f.Connect(state.DefaultProfile)
	if err == nil || !strings.Contains(err.Error(), `san_vpn up is running on profile "office"`) {
		t.Fatalf("Connect beside san_vpn up: %v", err)
	}
	if n := f.run.count(); n != 0 {
		t.Fatalf("runner started %d times", n)
	}
	if st := f.Status(); st.State != StateElsewhere || st.Profile != "office" || st.PID != os.Getpid()+1 {
		t.Fatalf("status %+v, want office elsewhere", st)
	}
	if ns, _ := f.Networks(); !ns[1].Running || ns[1].Here {
		t.Fatalf("networks %+v, want office running, not here", ns)
	}

	// A status file older than member.StaleAfter is a crashed up.
	f.upElsewhere(t, "office", time.Now().Add(-member.StaleAfter-time.Second), os.Getpid()+1)
	if err := f.Connect(state.DefaultProfile); err != nil {
		t.Fatalf("a stale status.json kept the network down: %v", err)
	}
}

func TestConnectRefusesWhileServiceRuns(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, "office", "home", "10.77.0.3")
	f.join(t, "lab", "home", "10.77.0.4")

	f.svcs.set("san_vpn-office", true)
	if err := f.Connect("office"); err == nil || !strings.Contains(err.Error(), "san_vpn service stop --profile office") {
		t.Fatalf("Connect beside the profile's service: %v", err)
	}
	f.svcs.set("san_vpn-office", false)

	// The service of another profile on the app's interface.
	home := filepath.Join(f.dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, serviceFile), []byte(`{"profile":"home","interface":"`+osnet.DefaultName+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f.svcs.set("san_vpn-home", true)
	if err := f.Connect("lab"); err == nil || !strings.Contains(err.Error(), `in use by the service of profile "home"`) {
		t.Fatalf("Connect beside a service on the same interface: %v", err)
	}
	// The service's own status.json says it is up.
	if err := state.Save(filepath.Join(home, state.StatusFile), node.Status{Updated: time.Now(), PID: 4242, Name: "home"}); err != nil {
		t.Fatal(err)
	}
	if st := f.Status(); st.State != StateElsewhere || st.Service != "san_vpn-home" || st.Profile != "home" {
		t.Fatalf("status %+v, want the home service", st)
	}
	if n := f.run.count(); n != 0 {
		t.Fatalf("runner started %d times", n)
	}
}

func TestConnectNeedsAdmin(t *testing.T) {
	f := newFixture(t, Options{Elevated: func() bool { return false }})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	if err := f.Connect(""); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("Connect unelevated: %v", err)
	}
	if f.Info().Elevated {
		t.Fatal("Info says elevated")
	}
}

func TestConnectFails(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	f.run.fail = errors.New("create tunnel: access denied")
	if err := f.Connect(""); err == nil || err.Error() != "create tunnel: access denied" {
		t.Fatalf("Connect: %v", err)
	}
	if st := f.Status(); st.State != StateStopped || st.Error != "create tunnel: access denied" {
		t.Fatalf("status %+v", st)
	}
	f.run.fail = nil
	if err := f.Connect(""); err != nil {
		t.Fatal(err)
	}
	if st := f.Status(); st.State != StateConnected || st.Error != "" {
		t.Fatalf("status %+v after a good Connect", st)
	}
	if err := f.Connect("lab"); err == nil {
		t.Fatal("connected a profile that never joined")
	}
}

func TestWatch(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var states []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.Watch(ctx, time.Hour, func(st Status) {
			mu.Lock()
			defer mu.Unlock()
			if len(states) == 0 || states[len(states)-1] != st.State {
				states = append(states, st.State)
			}
		})
	}()
	seen := func(want string) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(states) > 0 && states[len(states)-1] == want
		}
	}
	eventually(t, "the first status", seen(StateStopped))
	if err := f.Connect(""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected", seen(StateConnected)) // the hour-long tick never came
	if err := f.Disconnect(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stopped", seen(StateStopped))
	cancel()
	<-done
}

// ------------------------------------------------------------- settings ---

func TestSetIdle(t *testing.T) {
	f := newFixture(t, Options{})
	cfg := f.join(t, "office", "home", "10.77.0.3")
	load := func() node.Config {
		var c node.Config
		if err := state.Load(filepath.Join(f.dir, "profiles", "office", state.NodeFile), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, s := range []int{-1, 1, MinIdleSeconds - 1} {
		if err := f.SetIdle("", s); err == nil {
			t.Fatalf("SetIdle(%d) was taken", s)
		}
	}
	if got := load().Idle; got != 0 {
		t.Fatalf("a refused SetIdle wrote %v", time.Duration(got))
	}
	if err := f.SetIdle("", MinIdleSeconds); err != nil {
		t.Fatal(err)
	}
	if err := f.SetIdle("office", 300); err != nil {
		t.Fatal(err)
	}
	got := load()
	if time.Duration(got.Idle) != 5*time.Minute || got.PrivateKey != cfg.PrivateKey || got.RelayURL != cfg.RelayURL || got.IP != cfg.IP {
		t.Fatalf("node.json after SetIdle(300): %+v", got)
	}
	if ns, _ := f.Networks(); ns[0].IdleSeconds != 300 {
		t.Fatalf("networks %+v", ns)
	}
	if err := f.Connect(""); err != nil {
		t.Fatal(err)
	}
	if _, rc := f.run.call(0); time.Duration(rc.Idle) != 5*time.Minute {
		t.Fatalf("the runner got idle %v", time.Duration(rc.Idle))
	}
	if err := f.SetIdle("", 0); err != nil {
		t.Fatal(err)
	}
	if got := load().Idle; got != 0 {
		t.Fatalf("idle %v after SetIdle(0)", time.Duration(got))
	}
	if err := f.SetIdle("lab", 60); err == nil {
		t.Fatal("SetIdle on a profile that never joined")
	}
}

func TestSetNames(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, "office", "home", "10.77.0.3")
	f.join(t, "lab", "home", "10.77.0.4")
	if err := f.SetNames("office", false); err != nil {
		t.Fatal(err)
	}
	ns, _ := f.Networks()
	if ns[1].Names || !ns[0].Names {
		t.Fatalf("networks %+v, want names off for office only", ns)
	}
	if err := f.Connect("office"); err != nil {
		t.Fatal(err)
	}
	if o, _ := f.run.call(0); !o.NoDNS {
		t.Fatal("names off, but the runner was not told")
	}
	if err := f.Disconnect(); err != nil {
		t.Fatal(err)
	}
	// The domain the relay sent is kept, and survives the setting.
	if err := f.SetNames("office", true); err != nil {
		t.Fatal(err)
	}
	ns, _ = f.Networks()
	if !ns[1].Names || ns[1].Domain != "corp" {
		t.Fatalf("networks %+v, want names on and domain corp", ns)
	}
	if err := f.Connect("office"); err != nil {
		t.Fatal(err)
	}
	if o, _ := f.run.call(1); o.NoDNS {
		t.Fatal("names on, but the runner was told off")
	}
	if err := f.SetNames("nope", true); err == nil {
		t.Fatal("SetNames on a profile that never joined")
	}
}

// ---------------------------------------------------------------- relay ---

func TestPingRelay(t *testing.T) {
	var gets atomic.Int64
	var header atomic.Value
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		header.Store(r.Header.Get(wire.SkipAntiPhishingHeader) + "|" + r.Header.Get("X-Tunnel-Authorization") + "|" + r.URL.Path)
		_, _ = w.Write([]byte("san_vpn relay"))
	}))
	defer ts.Close()
	f := newFixture(t, Options{})
	cfg := f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	cfg.RelayURL, cfg.Headers = ts.URL+"/", map[string]string{"X-Tunnel-Authorization": "tunnel abc"}
	if err := state.Save(filepath.Join(f.dir, state.NodeFile), cfg); err != nil {
		t.Fatal(err)
	}
	ms, err := f.PingRelay(context.Background(), "")
	if err != nil || ms < 0 || ms > 5000 {
		t.Fatalf("PingRelay = %d, %v", ms, err)
	}
	if n := gets.Load(); n != 2 {
		t.Fatalf("%d requests, want 2: one to open the connection, one timed", n)
	}
	if h := header.Load(); h != "true|tunnel abc|/" {
		t.Fatalf("request %q", h)
	}
	ts.Close()
	if _, err := f.PingRelay(context.Background(), ""); err == nil {
		t.Fatal("pinged a relay that is gone")
	}
}

func TestCheckUpdate(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/v0.7.0", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer gh.Close()
	for _, tc := range []struct {
		version      string
		newer, local bool
	}{
		{"v0.6.0", true, false},
		{"v0.7.0", false, false},
		{"dev", false, true},
	} {
		f := newFixture(t, Options{Version: tc.version, Releases: gh.URL})
		u, err := f.CheckUpdate(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want := Update{Current: tc.version, Latest: "v0.7.0", Newer: tc.newer, Local: tc.local, URL: gh.URL + "/releases/tag/v0.7.0"}
		if u != want {
			t.Fatalf("%s: got %+v, want %+v", tc.version, u, want)
		}
	}
}

func TestLogs(t *testing.T) {
	f := newFixture(t, Options{})
	f.join(t, state.DefaultProfile, "home", "10.77.0.2")
	if err := f.Connect(""); err != nil {
		t.Fatal(err)
	}
	logs := strings.Join(f.Logs(), "\n")
	if !strings.Contains(logs, "connecting profile=default name=home") {
		t.Fatalf("logs:\n%s", logs)
	}
	r := newRing(3)
	for _, s := range []string{"a", "b", "c", "d"} {
		r.add(s)
	}
	if got := strings.Join(r.lines(), ""); got != "bcd" {
		t.Fatalf("ring kept %q", got)
	}
}
