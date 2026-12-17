package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/state"
)

// fakeManager stands in for the Windows Service Control Manager or systemd.
type fakeManager struct {
	states map[string]svcState
	specs  map[string]svcSpec
	calls  []string
}

func (f *fakeManager) Supported() error { return nil }
func (f *fakeManager) State(name string) (svcState, error) {
	if st, ok := f.states[name]; ok {
		return st, nil
	}
	return svcNotInstalled, nil
}
func (f *fakeManager) Install(spec svcSpec) error {
	f.calls = append(f.calls, "install "+spec.Name)
	f.specs[spec.Name] = spec
	if _, ok := f.states[spec.Name]; !ok {
		f.states[spec.Name] = svcStopped
	}
	return nil
}
func (f *fakeManager) Uninstall(name string, last bool) error {
	f.calls = append(f.calls, fmt.Sprintf("uninstall %s last=%v", name, last))
	delete(f.states, name)
	delete(f.specs, name)
	return nil
}
func (f *fakeManager) Start(name string) error {
	f.calls = append(f.calls, "start "+name)
	f.states[name] = svcRunning
	return nil
}
func (f *fakeManager) Stop(name string) error {
	f.calls = append(f.calls, "stop "+name)
	f.states[name] = svcStopped
	return nil
}
func (f *fakeManager) Logs(_ context.Context, spec svcSpec, logDir string, lines int, follow bool, w io.Writer) error {
	return tailLog(context.Background(), logDir, lines, false, w, time.Millisecond)
}

type fakeServices struct {
	*serviceEnv
	fm      *fakeManager
	secured []string
	admin   bool
	exePath string
	vers    map[string]string
}

// useFakeServices gives the test a service manager and folders of its own.
func useFakeServices(t *testing.T) *fakeServices {
	t.Helper()
	base := t.TempDir()
	f := &fakeServices{fm: &fakeManager{states: map[string]svcState{}, specs: map[string]svcSpec{}}, admin: true, vers: map[string]string{}}
	f.exePath = filepath.Join(base, "downloads", "san_vpn.exe")
	if err := os.MkdirAll(filepath.Dir(f.exePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.exePath, []byte("binary one"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.serviceEnv = &serviceEnv{
		m:       f.fm,
		root:    filepath.Join(base, "programdata", "san_vpn"),
		binDir:  filepath.Join(base, "programfiles", "san_vpn"),
		binName: "san_vpn.exe",
		name:    func(p string) string { return "san_vpn-" + p },
		secure: func(dir string) error {
			f.secured = append(f.secured, dir)
			return nil
		},
		elevated:  func() bool { return f.admin },
		exe:       func() (string, error) { return f.exePath, nil },
		versionOf: func(path string) string { return f.vers[path] },
	}
	old := services
	services = func() *serviceEnv { return f.serviceEnv }
	t.Cleanup(func() { services = old })
	return f
}

// No test reaches this machine's real services: each sees a fake manager.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "san_vpn-services")
	if err != nil {
		panic(err)
	}
	env := &serviceEnv{
		m:         &fakeManager{states: map[string]svcState{}, specs: map[string]svcSpec{}},
		root:      filepath.Join(dir, "root"),
		binDir:    filepath.Join(dir, "bin"),
		binName:   "san_vpn.exe",
		name:      func(p string) string { return "san_vpn-" + p },
		secure:    func(string) error { return nil },
		elevated:  func() bool { return false },
		exe:       os.Executable,
		versionOf: func(string) string { return "" },
	}
	services = func() *serviceEnv { return env }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// joined makes a node directory with profile home joined to a live relay.
func joined(t *testing.T, profile string) string {
	t.Helper()
	relayDir, nodeDir := startRelay(t), t.TempDir()
	mustRun(t, "--state", nodeDir, "join", "--profile", profile, inviteFrom(t, relayDir, "home"))
	return nodeDir
}

// install copies the membership, registers the service, starts it; a second
// install changes only what its flags name and restarts the service.
func TestServiceInstall(t *testing.T) {
	f := useFakeServices(t)
	nodeDir := joined(t, "home")
	var src node.Config
	if err := state.Load(filepath.Join(nodeDir, "profiles", "home", state.NodeFile), &src); err != nil {
		t.Fatal(err)
	}

	out := mustRun(t, "--state", nodeDir, "service", "install", "--profile", "home", "--on-demand", "--interface", "sv-home", "--mtu", "1380", "--no-dns")
	if !strings.Contains(out, "installed service san_vpn-home (San VPN (home)), started at boot") || !strings.Contains(out, "state     running") {
		t.Fatalf("install said:\n%s", out)
	}
	sdir := filepath.Join(f.root, "home")
	spec := f.fm.specs["san_vpn-home"]
	if spec.Exe != filepath.Join(f.binDir, "san_vpn.exe") || !slices.Equal(spec.Args, []string{"service", "run", "--profile", "home"}) || spec.Display != "San VPN (home)" {
		t.Fatalf("registered %+v", spec)
	}
	if b, err := os.ReadFile(spec.Exe); err != nil || string(b) != "binary one" {
		t.Fatalf("binary not copied beside the service: %q %v", b, err)
	}
	if !slices.Contains(f.secured, sdir) || !slices.Contains(f.secured, f.root) {
		t.Fatalf("not locked to administrators: %v", f.secured)
	}
	var cp node.Config
	if err := state.Load(filepath.Join(sdir, state.NodeFile), &cp); err != nil {
		t.Fatal(err)
	}
	if cp.PrivateKey != src.PrivateKey || cp.IP != src.IP || cp.RelayURL != src.RelayURL || cp.Idle != node.Duration(node.DefaultIdle) {
		t.Fatalf("copy %+v\nsource %+v", cp, src)
	}
	var sc serviceConfig
	if err := state.Load(filepath.Join(sdir, serviceFile), &sc); err != nil {
		t.Fatal(err)
	}
	if sc.Interface != "sv-home" || sc.MTU != 1380 || !sc.NoDNS || sc.NoFirewall || sc.LogLevel != "info" || sc.Source != filepath.Join(nodeDir, "profiles", "home") {
		t.Fatalf("settings %+v", sc)
	}
	// The source is left as it was: on demand was set for the service only.
	var again node.Config
	if err := state.Load(filepath.Join(nodeDir, "profiles", "home", state.NodeFile), &again); err != nil || again.Idle != 0 {
		t.Fatalf("the source membership changed: %+v %v", again, err)
	}

	// Again, with one flag: the rest stays; the running service restarts.
	f.fm.calls = nil
	out = mustRun(t, "--state", nodeDir, "--log-level", "debug", "service", "install", "--profile", "home", "--mtu", "1400")
	if !strings.Contains(out, "updated service san_vpn-home") {
		t.Fatalf("reinstall said:\n%s", out)
	}
	sc = serviceConfig{}
	if err := state.Load(filepath.Join(sdir, serviceFile), &sc); err != nil {
		t.Fatal(err)
	}
	if sc.Interface != "sv-home" || sc.MTU != 1400 || !sc.NoDNS || sc.LogLevel != "debug" {
		t.Fatalf("settings after reinstall %+v", sc)
	}
	cp = node.Config{}
	if err := state.Load(filepath.Join(sdir, state.NodeFile), &cp); err != nil || cp.Idle != node.Duration(node.DefaultIdle) {
		t.Fatalf("on demand lost on reinstall: %+v %v", cp, err)
	}
	if want := []string{"install san_vpn-home", "stop san_vpn-home", "start san_vpn-home"}; !slices.Equal(f.fm.calls, want) {
		t.Fatalf("calls %v, want %v", f.fm.calls, want)
	}
	// --on-demand=false turns it off for the service.
	mustRun(t, "--state", nodeDir, "service", "install", "--profile", "home", "--on-demand=false")
	cp = node.Config{}
	if err := state.Load(filepath.Join(sdir, state.NodeFile), &cp); err != nil || cp.Idle != 0 {
		t.Fatalf("on demand still on: %+v %v", cp, err)
	}
}

func TestServiceInstallRefusals(t *testing.T) {
	f := useFakeServices(t)
	nodeDir := joined(t, "home")

	f.admin = false
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "home"); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("unelevated install: %v", err)
	}
	f.admin = true
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "office"); err == nil || !strings.Contains(err.Error(), `profile "office" has not joined`) {
		t.Fatalf("install of an unjoined profile: %v", err)
	}
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "profiles"); err == nil || !strings.Contains(err.Error(), "cannot run as a service") {
		t.Fatalf("install of a reserved name: %v", err)
	}
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "home", "--interface", "a name with spaces"); err == nil || !strings.Contains(err.Error(), "--interface") {
		t.Fatalf("bad interface: %v", err)
	}
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "home", "--idle", "5s"); err == nil || !strings.Contains(err.Error(), "at least 30s") {
		t.Fatalf("bad idle: %v", err)
	}
	if len(f.fm.specs) != 0 {
		t.Fatalf("a refused install registered %v", f.fm.specs)
	}

	// A typed `up` on the profile: the service would fight it.
	status := filepath.Join(nodeDir, "profiles", "home", state.StatusFile)
	if err := state.Save(status, node.Status{Updated: time.Now(), PID: 4242}); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--state", nodeDir, "service", "install", "--profile", "home"); err == nil || !strings.Contains(err.Error(), "san_vpn up is running on profile \"home\" (pid 4242); stop it first") {
		t.Fatalf("install while up runs: %v", err)
	}
	if err := os.Remove(status); err != nil {
		t.Fatal(err)
	}

	// Two services on one interface.
	mustRun(t, "--state", nodeDir, "service", "install", "--profile", "home")
	other := joined(t, "office")
	if _, err := run(t, "--state", other, "service", "install", "--profile", "office"); err == nil || !strings.Contains(err.Error(), "--interface sv-office") {
		t.Fatalf("second service on the same interface: %v", err)
	}
	mustRun(t, "--state", other, "service", "install", "--profile", "office", "--interface", "sv-office")
	if len(f.fm.specs) != 2 {
		t.Fatalf("services %v", f.fm.specs)
	}
	// With two, the commands want --profile.
	if _, err := run(t, "service", "status"); err == nil || !strings.Contains(err.Error(), "home, office; pick one with --profile") {
		t.Fatalf("status with two services: %v", err)
	}
}

// A typed `up` refuses a profile its service runs, and an interface another
// profile's service holds.
func TestUpRefusesWhileServiceRuns(t *testing.T) {
	f := useFakeServices(t)
	if err := serviceConflict(f.serviceEnv, "home", "san_vpn"); err != nil {
		t.Fatalf("no service, refused: %v", err)
	}
	f.fm.states["san_vpn-home"] = svcRunning
	err := serviceConflict(f.serviceEnv, "home", "san_vpn")
	if err == nil || err.Error() != "already running as a service (home); use `san_vpn service stop --profile home` first" {
		t.Fatalf("got %v", err)
	}
	f.fm.states["san_vpn-default"] = svcStarting
	if err := serviceConflict(f.serviceEnv, "default", "san_vpn"); err == nil || err.Error() != "already running as a service (default); use `san_vpn service stop` first" {
		t.Fatalf("got %v", err)
	}
	f.fm.states["san_vpn-default"] = svcStopped
	if err := serviceConflict(f.serviceEnv, "default", "san_vpn"); err != nil {
		t.Fatalf("stopped service refused: %v", err)
	}

	// home's service holds interface sv-home.
	if err := os.MkdirAll(filepath.Join(f.root, "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := state.Save(filepath.Join(f.root, "home", serviceFile), serviceConfig{Profile: "home", Interface: "sv-home"}); err != nil {
		t.Fatal(err)
	}
	if err := serviceConflict(f.serviceEnv, "office", "sv-home"); err == nil || !strings.Contains(err.Error(), `interface sv-home is in use by the service of profile "home"`) {
		t.Fatalf("got %v", err)
	}
	if err := serviceConflict(f.serviceEnv, "office", "san_vpn"); err != nil {
		t.Fatalf("other interface refused: %v", err)
	}
}

func TestServiceLifecycle(t *testing.T) {
	f := useFakeServices(t)
	nodeDir := joined(t, "home")
	mustRun(t, "--state", nodeDir, "service", "install", "--profile", "home")
	sdir := filepath.Join(f.root, "home")

	if out := mustRun(t, "service", "stop"); !strings.Contains(out, "service san_vpn-home: stopped") {
		t.Fatalf("stop said %s", out)
	}
	if out := mustRun(t, "service", "status"); !strings.Contains(out, "service san_vpn-home: stopped") || !strings.Contains(out, "start it with: san_vpn service start --profile home") {
		t.Fatalf("status said %s", out)
	}
	if out := mustRun(t, "--state", nodeDir, "service", "start"); !strings.Contains(out, "started") {
		t.Fatalf("start said %s", out)
	}
	if out := mustRun(t, "service", "restart"); !strings.Contains(out, "restarted") {
		t.Fatalf("restart said %s", out)
	}

	// The service reports into its copy; both status commands read it.
	if err := state.Save(filepath.Join(sdir, state.StatusFile), node.Status{
		Updated: time.Now(), PID: 77, Name: "home", IP: netip.MustParseAddr("10.77.0.1"),
		Network: netip.MustParsePrefix("10.77.0.0/24"), Relay: "http://relay", Connected: true, Since: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if out := mustRun(t, "service", "status"); !strings.Contains(out, "running") || !strings.Contains(out, "profile home (service)  connected to http://relay") {
		t.Fatalf("service status said:\n%s", out)
	}
	if out := mustRun(t, "--state", nodeDir, "status"); !strings.Contains(out, "profile home (service)  connected to http://relay") {
		t.Fatalf("status said:\n%s", out)
	}

	// Logs come from the service's folder.
	if err := os.MkdirAll(filepath.Join(sdir, "logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdir, "logs", logName), []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := mustRun(t, "service", "logs", "-n", "2"); out != "two\nthree\n" {
		t.Fatalf("logs %q", out)
	}

	// Uninstall keeps the copy unless --purge.
	out := mustRun(t, "service", "uninstall")
	if !strings.Contains(out, "removed service san_vpn-home") || !strings.Contains(out, "stays in "+sdir) {
		t.Fatalf("uninstall said:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(sdir, state.NodeFile)); err != nil {
		t.Fatalf("copy gone without --purge: %v", err)
	}
	if !slices.Contains(f.fm.calls, "uninstall san_vpn-home last=true") {
		t.Fatalf("calls %v", f.fm.calls)
	}
	out = mustRun(t, "service", "uninstall", "--profile", "home", "--purge")
	if !strings.Contains(out, "deleted "+sdir) || !strings.Contains(out, "deleted "+f.binDir) {
		t.Fatalf("purge said:\n%s", out)
	}
	for _, p := range []string{sdir, f.binDir} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left behind: %v", p, err)
		}
	}
	if _, err := run(t, "service", "uninstall", "--profile", "home"); err == nil || !strings.Contains(err.Error(), "has no service") {
		t.Fatalf("uninstall again: %v", err)
	}
	if _, err := run(t, "service", "start", "--profile", "home"); err == nil || !strings.Contains(err.Error(), "install it with: san_vpn service install --profile home") {
		t.Fatalf("start of nothing: %v", err)
	}
}

// The binary is copied when missing or different, and a newer release
// already installed stays.
func TestInstallBinary(t *testing.T) {
	f := useFakeServices(t)
	dst := f.bin()
	if _, note, err := f.installBinary(); err != nil || note != " (copied)" {
		t.Fatalf("first copy: %q %v", note, err)
	}
	if _, note, err := f.installBinary(); err != nil || note != "" {
		t.Fatalf("same binary: %q %v", note, err)
	}
	if err := os.WriteFile(f.exePath, []byte("binary two"), 0o755); err != nil {
		t.Fatal(err)
	}
	defer func(v string) { version = v }(version)
	version = "v0.8.0"
	f.vers[dst] = "v0.9.0"
	if _, note, err := f.installBinary(); err != nil || !strings.Contains(note, "kept: it is v0.9.0") {
		t.Fatalf("newer installed: %q %v", note, err)
	}
	f.vers[dst] = "v0.7.0"
	if _, note, err := f.installBinary(); err != nil || !strings.Contains(note, "updated") {
		t.Fatalf("older installed: %q %v", note, err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "binary two" {
		t.Fatalf("installed %q", b)
	}
	// Run from the installed binary itself: nothing to copy.
	f.exePath = dst
	if _, note, err := f.installBinary(); err != nil || note != "" {
		t.Fatalf("self: %q %v", note, err)
	}
}

func TestRenderUnit(t *testing.T) {
	u := renderUnit("/usr/local/bin/san_vpn")
	for _, want := range []string{
		"Description=San VPN (%i)\n",
		"Wants=network-online.target\nAfter=network-online.target\n",
		"ExecStart=/usr/local/bin/san_vpn service run --profile %i\n",
		"Restart=always\nRestartSec=5\n",
		"KillSignal=SIGTERM\n",
		"WantedBy=multi-user.target\n",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
}

func TestWindowsSettings(t *testing.T) {
	ws := windowsSettings(svcSpec{Name: "san_vpn-home", Display: "San VPN (home)", Exe: `C:\Program Files\san_vpn\san_vpn.exe`, Args: []string{"service", "run", "--profile", "home"}})
	if ws.BinaryPath != `"C:\Program Files\san_vpn\san_vpn.exe" service run --profile home` {
		t.Errorf("command line %s", ws.BinaryPath)
	}
	if !ws.AutoStart || !ws.DelayedAutoStart || !ws.RecoverOnNonCrash || ws.DisplayName != "San VPN (home)" {
		t.Errorf("settings %+v", ws)
	}
	want := []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second, time.Minute}
	if !slices.Equal(ws.Recovery, want) {
		t.Errorf("recovery %v, want three quick restarts then every minute", ws.Recovery)
	}
}

// systemdManager drives systemctl; a fake records what it runs.
func TestSystemdManager(t *testing.T) {
	var ran []string
	show := "LoadState=loaded\nActiveState=active\nUnitFileState=enabled\n"
	s := &systemdManager{
		unitDir: t.TempDir(),
		booted:  func() bool { return true },
		run: func(_ context.Context, w io.Writer, name string, args ...string) error {
			ran = append(ran, name+" "+strings.Join(args, " "))
			if len(args) > 0 && args[0] == "show" {
				_, _ = io.WriteString(w, show)
			}
			return nil
		},
	}
	for _, c := range []struct {
		show string
		want svcState
	}{
		{"LoadState=not-found\nActiveState=inactive\nUnitFileState=\n", svcNotInstalled},
		{"LoadState=loaded\nActiveState=inactive\nUnitFileState=disabled\n", svcNotInstalled},
		{"LoadState=loaded\nActiveState=inactive\nUnitFileState=enabled\n", svcStopped},
		{"LoadState=loaded\nActiveState=active\nUnitFileState=enabled\n", svcRunning},
		{"LoadState=loaded\nActiveState=activating\nUnitFileState=enabled\n", svcStarting},
		{"LoadState=loaded\nActiveState=failed\nUnitFileState=enabled\n", svcFailed},
		{"LoadState=loaded\nActiveState=active\nUnitFileState=disabled\n", svcRunning},
	} {
		show = c.show
		if got, err := s.State("san_vpn@home"); err != nil || got != c.want {
			t.Errorf("%q: %s %v, want %s", c.show, got, err, c.want)
		}
	}

	spec := svcSpec{Name: "san_vpn@home", Exe: "/usr/local/bin/san_vpn"}
	ran = nil
	if err := s.Install(spec); err != nil {
		t.Fatal(err)
	}
	if want := []string{"systemctl daemon-reload", "systemctl enable san_vpn@home"}; !slices.Equal(ran, want) {
		t.Fatalf("install ran %v", ran)
	}
	if b, err := os.ReadFile(filepath.Join(s.unitDir, unitName)); err != nil || string(b) != renderUnit(spec.Exe) {
		t.Fatalf("unit file %q %v", b, err)
	}
	ran = nil
	if err := s.Install(spec); err != nil {
		t.Fatal(err)
	}
	if want := []string{"systemctl enable san_vpn@home"}; !slices.Equal(ran, want) {
		t.Fatalf("unchanged unit still reloaded: %v", ran)
	}
	ran = nil
	if err := s.Uninstall("san_vpn@home", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.unitDir, unitName)); err != nil {
		t.Fatalf("template removed while other services use it: %v", err)
	}
	if err := s.Uninstall("san_vpn@home", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.unitDir, unitName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("template left after the last service: %v", err)
	}
	ran = nil
	var buf bytes.Buffer
	if err := s.Logs(context.Background(), spec, "", 50, true, &buf); err != nil {
		t.Fatal(err)
	}
	if want := []string{"journalctl -u san_vpn@home -n 50 --no-pager -o short-iso -f"}; !slices.Equal(ran, want) {
		t.Fatalf("logs ran %v", ran)
	}

	s.booted = func() bool { return false }
	if err := s.Supported(); err == nil || !strings.Contains(err.Error(), "needs systemd") {
		t.Fatalf("no systemd: %v", err)
	}
}

func TestRotatingLog(t *testing.T) {
	dir := t.TempDir()
	l, err := openLog(dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 39) + "\n" // 40 bytes
	for i := 0; i < 10; i++ {
		if _, err := io.WriteString(l, line); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{logName, logName + ".1", logName + ".2"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil || fi.Size() > 100 {
			t.Errorf("%s: %v %v", name, fi, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, logName+".3")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("kept more than %d old files", logKeep)
	}
}

func TestLastLines(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"a\nb\nc\n", 2, "b\nc\n"},
		{"a\nb\nc", 2, "b\nc"},
		{"a\nb\n", 5, "a\nb\n"},
		{"", 3, ""},
		{"a\n", 0, ""},
	} {
		if got := string(lastLines([]byte(c.in), c.n)); got != c.want {
			t.Errorf("lastLines(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// logs -f keeps up with the file, across a rotation.
func TestTailFollow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logName)
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- tailLog(ctx, dir, 10, true, pw, 10*time.Millisecond); pw.Close() }()
	read := func(want string) {
		t.Helper()
		buf := make([]byte, len(want))
		if _, err := io.ReadFull(pr, buf); err != nil || string(buf) != want {
			t.Fatalf("read %q %v, want %q", buf, err, want)
		}
	}
	read("old\n")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("new\n")
	_ = f.Close()
	read("new\n")
	if err := renameRetry(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read("after\n")
	cancel()
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
