package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/wargasipil/san_vpn/internal/member"
	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/update"
)

// A member can run as a service of the operating system, so it is on the
// network from boot with nobody logged in: a Windows service, or a systemd
// unit on Linux. Only members do; the relay is run another way (a dev tunnel
// host, Cloud Run).
//
// The service never reads the membership where `join` put it. `service
// install` copies it -- key, address, relay, on-demand settings -- into a
// folder of its own that only administrators (root) may read, and the service
// runs `up` from there. One service per profile; a machine in two networks
// runs two services, each on its own tunnel interface.

// serviceFile, in a service's folder, holds how the service brings the
// membership up: the flags `service install` was given.
const serviceFile = "service.json"

// serviceConfig is serviceFile.
type serviceConfig struct {
	Profile    string `json:"profile"`
	Interface  string `json:"interface"`
	MTU        int    `json:"mtu"`
	NoDNS      bool   `json:"no_dns,omitempty"`
	NoFirewall bool   `json:"no_firewall,omitempty"`
	LogLevel   string `json:"log_level"`
	// Source is where the membership was copied from, for the messages.
	Source    string    `json:"source"`
	Installed time.Time `json:"installed"`
}

// svcState is what the operating system says about a service.
type svcState string

const (
	svcNotInstalled svcState = "not installed"
	svcStopped      svcState = "stopped"
	svcStarting     svcState = "starting"
	svcRunning      svcState = "running"
	svcStopping     svcState = "stopping"
	svcFailed       svcState = "failed"
)

// active reports whether the service holds, or is about to hold, the tunnel.
func (s svcState) active() bool { return s == svcRunning || s == svcStarting || s == svcStopping }

// svcSpec is one service as the operating system registers it.
type svcSpec struct {
	Name        string   // san_vpn-home (Windows), san_vpn@home (Linux)
	Display     string   // San VPN (home)
	Description string   //
	Exe         string   // the installed binary
	Args        []string // service run --profile home
	Profile     string
}

// serviceManager is the operating system's service manager: the Windows
// Service Control Manager or systemd. Tests use a fake.
type serviceManager interface {
	// Supported says why services cannot run here, or nil.
	Supported() error
	State(name string) (svcState, error)
	// Install registers the service, or updates it, set to start at boot.
	Install(spec svcSpec) error
	// Uninstall removes it; last says no other san_vpn service remains, so
	// what they shared (systemd's template unit) may go too.
	Uninstall(name string, last bool) error
	Start(name string) error
	// Stop asks the service to stop and waits until it has.
	Stop(name string) error
	// Logs writes the last lines of the service's log, and with follow
	// keeps writing new ones until ctx ends.
	Logs(ctx context.Context, spec svcSpec, logDir string, lines int, follow bool, w io.Writer) error
}

// serviceEnv is where services live on this machine and who manages them.
type serviceEnv struct {
	m serviceManager
	// root holds one folder per service: the membership copy, serviceFile,
	// status.json and, on Windows, logs/.
	root string
	// binDir holds the binary the services run, under binName.
	binDir, binName string
	// name is the service's name for profile.
	name func(profile string) string
	// secure locks a folder to administrators (root).
	secure   func(dir string) error
	elevated func() bool
	// exe is the running binary; versionOf asks a binary its version.
	exe       func() (string, error)
	versionOf func(path string) string
	// relaunch offers to run args again as administrator, and says
	// whether it did (Windows only).
	relaunch func(what string, args []string, w io.Writer) bool
}

// services is this machine's serviceEnv; tests replace it.
var services = platformServices

func (e *serviceEnv) dir(profile string) string { return filepath.Join(e.root, profile) }
func (e *serviceEnv) bin() string               { return filepath.Join(e.binDir, e.binName) }

func (e *serviceEnv) spec(profile string) svcSpec {
	return svcSpec{
		Name:        e.name(profile),
		Display:     "San VPN (" + profile + ")",
		Description: "Keeps this machine on the san_vpn network of profile " + profile + ".",
		Exe:         e.bin(),
		Args:        []string{"service", "run", "--profile", profile},
		Profile:     profile,
	}
}

// admin stops a command that needs an administrator early, with the fix in
// the message; on Windows it first offers to open an administrator window.
func (e *serviceEnv) admin(what string) error {
	if e.elevated() {
		return nil
	}
	if e.relaunch != nil && e.relaunch(what, os.Args[1:], os.Stderr) {
		return errRelaunched
	}
	return fmt.Errorf("%s needs an administrator terminal on Windows, or root (sudo) on Linux", what)
}

// errRelaunched ends a command that carries on in an administrator window.
var errRelaunched = errors.New("continued in the administrator window")

// installed lists the profiles that have a service folder with a
// serviceFile, by name. Folders it cannot read are skipped.
func (e *serviceEnv) installed() []string {
	entries, err := os.ReadDir(e.root)
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range entries {
		if !d.IsDir() || state.ValidProfile(d.Name()) != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.root, d.Name(), serviceFile)); err == nil {
			out = append(out, d.Name())
		}
	}
	slices.Sort(out)
	return out
}

// reservedProfiles cannot be services: on Windows the service folders share
// C:\ProgramData\san_vpn with the node directory, where profiles/ holds the
// other memberships.
var reservedProfiles = []string{"profiles", "logs"}

func validServiceProfile(name string) error {
	if err := state.ValidProfile(name); err != nil {
		return err
	}
	if slices.Contains(reservedProfiles, name) {
		return fmt.Errorf("profile %q cannot run as a service: the name is taken by san_vpn's own folder; rename it with san_vpn profile rename", name)
	}
	return nil
}

// serviceConflict refuses a typed `up` on profile, or on iface, while a
// service holds them: two tunnels with one key, or on one interface, fight.
func serviceConflict(e *serviceEnv, profile, iface string) error {
	if e.m.Supported() != nil {
		return nil
	}
	if st, err := e.m.State(e.name(profile)); err == nil && st.active() {
		return fmt.Errorf("already running as a service (%s); use `san_vpn service stop%s` first", profile, profileArg(profile))
	}
	for _, other := range e.installed() {
		var sc serviceConfig
		if other == profile || state.Load(filepath.Join(e.dir(other), serviceFile), &sc) != nil || sc.Interface != iface {
			continue
		}
		if st, err := e.m.State(e.name(other)); err == nil && st.active() {
			return fmt.Errorf("interface %s is in use by the service of profile %q; stop it (san_vpn service stop --profile %s) or pick another --interface", iface, other, other)
		}
	}
	return nil
}

func profileArg(profile string) string {
	if profile == state.DefaultProfile {
		return ""
	}
	return " --profile " + profile
}

// ---------------------------------------------------------------- commands ---

func serviceCommand() *cli.Command {
	profile := func() cli.Flag {
		return &cli.StringFlag{Name: "profile", Sources: cli.EnvVars("SAN_VPN_PROFILE"), Usage: "the service of profile `name` (default: the only service, else the current profile)"}
	}
	return &cli.Command{
		Name:  "service",
		Usage: "run this machine's membership as a service, so it is on the network from boot",
		Commands: []*cli.Command{
			{
				Name:  "install",
				Usage: "copy the profile's membership for the service, register it to start at boot, and start it; run again to change its settings",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "profile", Sources: cli.EnvVars("SAN_VPN_PROFILE"), Usage: "which membership, by profile `name`; the service is named after it (default: the current profile)"},
					&cli.StringFlag{Name: "interface", Value: osnet.DefaultName, Usage: "tunnel interface name (kept from the last install when not given)"},
					&cli.IntFlag{Name: "mtu", Value: osnet.DefaultMTU, Usage: "tunnel MTU (kept from the last install when not given)"},
					&cli.BoolFlag{Name: "no-firewall", Usage: "on Windows, do not add the inbound firewall rule for the other members"},
					&cli.BoolFlag{Name: "no-dns", Usage: "do not answer or resolve the members' names"},
					&cli.DurationFlag{Name: "idle", Usage: "on demand: close the relay connection after this long without traffic (0 stays connected)"},
					&cli.BoolFlag{Name: "on-demand", Usage: "on demand with the default idle time, as --idle " + node.DefaultIdle.String() + "; --on-demand=false stays connected"},
					&cli.DurationFlag{Name: "idle-poll", Usage: "while asleep, how often to ask the relay whether another member wants this machine"},
				},
				Action: runServiceInstall,
			},
			{Name: "status", Usage: "show the service and its connection", Flags: []cli.Flag{profile()}, Action: runServiceStatus},
			{Name: "start", Usage: "start the service", Flags: []cli.Flag{profile()}, Action: runServiceStart},
			{Name: "stop", Usage: "stop the service; it takes its tunnel, firewall rule and names down", Flags: []cli.Flag{profile()}, Action: runServiceStop},
			{Name: "restart", Usage: "stop and start the service", Flags: []cli.Flag{profile()}, Action: runServiceRestart},
			{
				Name:  "uninstall",
				Usage: "stop and remove the service; its membership copy stays unless --purge",
				Flags: []cli.Flag{
					profile(),
					&cli.BoolFlag{Name: "purge", Usage: "also delete the service's membership copy and logs (and, with the last service, the installed binary on Windows)"},
				},
				Action: runServiceUninstall,
			},
			{
				Name:  "logs",
				Usage: "show the service's log",
				Flags: []cli.Flag{
					profile(),
					&cli.BoolFlag{Name: "follow", Aliases: []string{"f"}, Usage: "keep printing new lines"},
					&cli.IntFlag{Name: "lines", Aliases: []string{"n"}, Value: 100, Usage: "how many of the last lines to show"},
				},
				Action: runServiceLogs,
			},
			{
				Name:   "run",
				Usage:  "what the service manager starts; not for typing",
				Hidden: true,
				Flags:  []cli.Flag{&cli.StringFlag{Name: "profile", Required: true}},
				Action: runServiceRun,
			},
		},
	}
}

// serviceProfile is the profile a service command works on: --profile, else
// the only service, else the current profile.
func serviceProfile(cmd *cli.Command, e *serviceEnv) (string, error) {
	if name := cmd.String("profile"); name != "" {
		return name, validServiceProfile(name)
	}
	switch got := e.installed(); len(got) {
	case 0:
	case 1:
		return got[0], nil
	default:
		return "", fmt.Errorf("this machine has services for profiles %s; pick one with --profile", strings.Join(got, ", "))
	}
	dir, _, err := nodeDir(cmd)
	if err != nil {
		return "", err
	}
	name, err := state.CurrentProfile(dir)
	if err != nil {
		return state.DefaultProfile, nil
	}
	return name, nil
}

// mustBeInstalled says how to install the service when it is not there.
func mustBeInstalled(e *serviceEnv, profile string) (svcState, error) {
	st, err := e.m.State(e.name(profile))
	if err != nil {
		return st, err
	}
	if st == svcNotInstalled {
		return st, fmt.Errorf("profile %q has no service; install it with: san_vpn service install%s", profile, profileArg(profile))
	}
	return st, nil
}

func runServiceInstall(ctx context.Context, cmd *cli.Command) error {
	e := services()
	if err := e.m.Supported(); err != nil {
		return err
	}
	if err := e.admin("san_vpn service install"); err != nil {
		return err
	}
	dir, _, err := nodeDir(cmd)
	if err != nil {
		return err
	}
	profile, err := memberProfile(cmd, dir, false)
	if err != nil {
		return memberErr("san_vpn service install", err)
	}
	if err := validServiceProfile(profile); err != nil {
		return err
	}
	var src node.Config
	if err := state.Load(filepath.Join(state.ProfileDir(dir, profile), state.NodeFile), &src); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return notJoined(dir, profile)
		}
		return memberErr("san_vpn service install", err)
	}
	if err := src.Validate(); err != nil {
		return err
	}
	if run, st, ok := member.Running(dir); ok {
		return fmt.Errorf("san_vpn up is running on profile %q (pid %d); stop it first, so it and the service do not fight over the tunnel", run, st.PID)
	}

	sdir := e.dir(profile)
	sc, had := serviceConfig{Interface: osnet.DefaultName, MTU: osnet.DefaultMTU, LogLevel: "info"}, false
	if err := state.Load(filepath.Join(sdir, serviceFile), &sc); err == nil {
		had = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := serviceFlags(cmd, &sc); err != nil {
		return err
	}
	sc.Profile, sc.Source, sc.Installed = profile, state.ProfileDir(dir, profile), time.Now().UTC().Truncate(time.Second)
	for _, other := range e.installed() {
		var oc serviceConfig
		if other != profile && state.Load(filepath.Join(e.dir(other), serviceFile), &oc) == nil && oc.Interface == sc.Interface {
			return fmt.Errorf("interface %s is already the service of profile %q's; give this one its own, e.g. --interface %s", sc.Interface, other, suggestInterface(profile))
		}
	}

	// The membership from where join put it, with the on-demand settings
	// the service had (or, the first time, the profile's own), then the flags.
	cfg := src
	var had2 node.Config
	if state.Load(filepath.Join(sdir, state.NodeFile), &had2) == nil {
		cfg.Idle, cfg.IdlePoll = had2.Idle, had2.IdlePoll
	}
	if _, err := onDemandFlags(cmd, &cfg); err != nil {
		return err
	}

	if _, err := os.Stat(e.root); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(e.root, 0o700); err != nil {
			return err
		}
		if err := e.secure(e.root); err != nil {
			return fmt.Errorf("restrict %s: %w", e.root, err)
		}
	}
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		return err
	}
	if err := e.secure(sdir); err != nil {
		return fmt.Errorf("restrict %s: %w", sdir, err)
	}
	if err := state.Save(filepath.Join(sdir, state.NodeFile), &cfg); err != nil {
		return err
	}
	if err := state.Save(filepath.Join(sdir, serviceFile), &sc); err != nil {
		return err
	}

	bin, binNote, err := e.installBinary()
	if err != nil {
		return err
	}
	spec := e.spec(profile)
	before, err := e.m.State(spec.Name)
	if err != nil {
		return err
	}
	if err := e.m.Install(spec); err != nil {
		return err
	}
	// Start it, or restart it so it runs the new settings and binary.
	if before.active() {
		if err := e.m.Stop(spec.Name); err != nil {
			return err
		}
	}
	if err := e.m.Start(spec.Name); err != nil {
		return err
	}
	now, _ := e.m.State(spec.Name)

	w := cmd.Root().Writer
	verb := "installed"
	if before != svcNotInstalled || had {
		verb = "updated"
	}
	fmt.Fprintf(w, "%s service %s (%s), started at boot\n", verb, spec.Name, spec.Display)
	fmt.Fprintf(w, "  member    %s %s via %s\n", cfg.Name, cfg.Prefix(), cfg.RelayURL)
	fmt.Fprintf(w, "  copied    from %s to %s\n", sc.Source, sdir)
	fmt.Fprintf(w, "  binary    %s%s\n", bin, binNote)
	fmt.Fprintf(w, "  settings  %s\n", settingsLine(sc, cfg))
	fmt.Fprintf(w, "  state     %s\n", now)
	fmt.Fprintf(w, "See it with: san_vpn service status%s\n", profileArg(profile))
	fmt.Fprintln(w, "The service runs from the copy: after a new join or profile change, run service install again.")
	return nil
}

// serviceFlags applies install's flags to sc; flags not given keep what the
// last install chose.
func serviceFlags(cmd *cli.Command, sc *serviceConfig) error {
	if cmd.IsSet("interface") {
		sc.Interface = cmd.String("interface")
	}
	if cmd.IsSet("mtu") {
		sc.MTU = int(cmd.Int("mtu"))
	}
	if cmd.IsSet("no-dns") {
		sc.NoDNS = cmd.Bool("no-dns")
	}
	if cmd.IsSet("no-firewall") {
		sc.NoFirewall = cmd.Bool("no-firewall")
	}
	if cmd.IsSet("log-level") {
		sc.LogLevel = cmd.String("log-level")
	}
	if err := validInterface(sc.Interface); err != nil {
		return err
	}
	if sc.MTU < 576 || sc.MTU > 65535 {
		return fmt.Errorf("--mtu %d: between 576 and 65535", sc.MTU)
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(sc.LogLevel)); err != nil {
		return fmt.Errorf("bad --log-level %q", sc.LogLevel)
	}
	return nil
}

// validInterface keeps interface names to what both systems take: Linux
// allows 15 bytes; the characters are what a command line and a firewall
// rule name carry without quoting trouble.
func validInterface(name string) error {
	if name == "" || len(name) > 15 || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-.") != "" {
		return fmt.Errorf("--interface %q: up to 15 letters, digits, '-', '_' or '.'", name)
	}
	return nil
}

func suggestInterface(profile string) string {
	s := "sv-" + profile
	if len(s) > 15 {
		s = s[:15]
	}
	return strings.TrimRight(s, "-")
}

func settingsLine(sc serviceConfig, cfg node.Config) string {
	parts := []string{"interface " + sc.Interface, fmt.Sprintf("mtu %d", sc.MTU)}
	if cfg.Idle > 0 {
		parts = append(parts, "on demand (idle "+time.Duration(cfg.Idle).String()+")")
	} else {
		parts = append(parts, "always connected")
	}
	if sc.NoDNS {
		parts = append(parts, "no names")
	}
	if sc.NoFirewall {
		parts = append(parts, "no firewall rule")
	}
	return strings.Join(append(parts, "log "+sc.LogLevel), ", ")
}

// installBinary puts this binary where the services run it from, so a
// service never points at a download folder. A binary already there that
// is a newer release stays.
func (e *serviceEnv) installBinary() (path, note string, err error) {
	dst := e.bin()
	self, err := e.exe()
	if err != nil {
		return "", "", err
	}
	if samePath(self, dst) {
		return dst, "", nil
	}
	mine, err := os.ReadFile(self)
	if err != nil {
		return "", "", err
	}
	have, err := os.ReadFile(dst)
	switch {
	case err == nil && bytes.Equal(have, mine):
		return dst, "", nil
	case err == nil:
		if v := e.versionOf(dst); v != "" {
			if newer, ok := update.Newer(version, v); ok && newer {
				return dst, fmt.Sprintf(" (kept: it is %s, newer than this %s)", v, version), nil
			}
		}
	case !errors.Is(err, os.ErrNotExist):
		return "", "", err
	}
	if err := os.MkdirAll(e.binDir, 0o755); err != nil {
		return "", "", err
	}
	fresh := dst + ".new"
	if err := os.WriteFile(fresh, mine, 0o755); err != nil {
		return "", "", err
	}
	if _, serr := os.Stat(dst); errors.Is(serr, os.ErrNotExist) {
		if err := os.Rename(fresh, dst); err != nil {
			return "", "", err
		}
		return dst, " (copied)", nil
	}
	if err := update.Replace(dst, fresh); err != nil {
		_ = os.Remove(fresh)
		return "", "", fmt.Errorf("replace %s: %w", dst, err)
	}
	return dst, " (updated to this " + version + ")", nil
}

func samePath(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func runServiceStatus(_ context.Context, cmd *cli.Command) error {
	e := services()
	if err := e.m.Supported(); err != nil {
		return err
	}
	profile, err := serviceProfile(cmd, e)
	if err != nil {
		return err
	}
	spec := e.spec(profile)
	st, err := mustBeInstalled(e, profile)
	if err != nil {
		return err
	}
	w := cmd.Root().Writer
	fmt.Fprintf(w, "service %s: %s, starts at boot\n", spec.Name, st)
	sdir := e.dir(profile)
	var sc serviceConfig
	var cfg node.Config
	if err := state.Load(filepath.Join(sdir, serviceFile), &sc); err != nil {
		if errors.Is(err, os.ErrPermission) {
			fmt.Fprintf(w, "its membership copy is in %s; an administrator terminal (sudo) shows more\n", sdir)
			return nil
		}
		return err
	}
	_ = state.Load(filepath.Join(sdir, state.NodeFile), &cfg)
	fmt.Fprintf(w, "membership copy %s (from %s)\nsettings %s\n\n", sdir, sc.Source, settingsLine(sc, cfg))
	if !st.active() {
		fmt.Fprintf(w, "start it with: san_vpn service start%s\n", profileArg(profile))
		return nil
	}
	var ns node.Status
	if err := state.Load(filepath.Join(sdir, state.StatusFile), &ns); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(w, "%s (%s) has not reported yet; see san_vpn service logs%s\n", cfg.Name, cfg.Prefix(), profileArg(profile))
			return nil
		}
		return err
	}
	return printStatus(w, ns, profile, ", service", false)
}

func runServiceStart(ctx context.Context, cmd *cli.Command) error {
	return serviceAction(cmd, "start", func(e *serviceEnv, profile string, st svcState) (string, error) {
		if st.active() {
			return "already " + string(st), nil
		}
		dir, _, err := nodeDir(cmd)
		if err == nil {
			if run, ust, ok := member.Running(dir); ok {
				return "", fmt.Errorf("san_vpn up is running on profile %q (pid %d); stop it first", run, ust.PID)
			}
		}
		if err := e.m.Start(e.name(profile)); err != nil {
			return "", err
		}
		return "started", nil
	})
}

func runServiceStop(ctx context.Context, cmd *cli.Command) error {
	return serviceAction(cmd, "stop", func(e *serviceEnv, profile string, st svcState) (string, error) {
		if !st.active() {
			return "already " + string(st), nil
		}
		if err := e.m.Stop(e.name(profile)); err != nil {
			return "", err
		}
		return "stopped; it starts again at boot (san_vpn service uninstall removes it)", nil
	})
}

func runServiceRestart(ctx context.Context, cmd *cli.Command) error {
	return serviceAction(cmd, "restart", func(e *serviceEnv, profile string, st svcState) (string, error) {
		if st.active() {
			if err := e.m.Stop(e.name(profile)); err != nil {
				return "", err
			}
		}
		if err := e.m.Start(e.name(profile)); err != nil {
			return "", err
		}
		return "restarted", nil
	})
}

func serviceAction(cmd *cli.Command, what string, do func(e *serviceEnv, profile string, st svcState) (string, error)) error {
	e := services()
	if err := e.m.Supported(); err != nil {
		return err
	}
	if err := e.admin("san_vpn service " + what); err != nil {
		return err
	}
	profile, err := serviceProfile(cmd, e)
	if err != nil {
		return err
	}
	st, err := mustBeInstalled(e, profile)
	if err != nil {
		return err
	}
	msg, err := do(e, profile, st)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.Root().Writer, "service %s: %s\n", e.name(profile), msg)
	return nil
}

func runServiceUninstall(ctx context.Context, cmd *cli.Command) error {
	e := services()
	if err := e.m.Supported(); err != nil {
		return err
	}
	if err := e.admin("san_vpn service uninstall"); err != nil {
		return err
	}
	profile, err := serviceProfile(cmd, e)
	if err != nil {
		return err
	}
	name, sdir := e.name(profile), e.dir(profile)
	st, err := e.m.State(name)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(sdir)
	if st == svcNotInstalled && errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("profile %q has no service", profile)
	}
	w := cmd.Root().Writer
	others := slices.DeleteFunc(e.installed(), func(p string) bool { return p == profile })
	if st != svcNotInstalled {
		if st.active() {
			if err := e.m.Stop(name); err != nil {
				return err
			}
		}
		if err := e.m.Uninstall(name, len(others) == 0); err != nil {
			return err
		}
		fmt.Fprintf(w, "removed service %s\n", name)
	}
	if !cmd.Bool("purge") {
		if statErr == nil {
			fmt.Fprintf(w, "its membership copy stays in %s (only administrators can read it); delete it with: san_vpn service uninstall --purge%s\n", sdir, profileArg(profile))
		}
		return nil
	}
	if err := os.RemoveAll(sdir); err != nil {
		return err
	}
	fmt.Fprintf(w, "deleted %s\n", sdir)
	if len(others) == 0 {
		_ = os.Remove(e.root) // only when empty: on Windows it is also the node directory
	}
	if len(others) == 0 && e.ownsBinDir() {
		self, _ := e.exe()
		if !strings.HasPrefix(strings.ToLower(filepath.Clean(self)), strings.ToLower(filepath.Clean(e.binDir))+string(filepath.Separator)) {
			if err := os.RemoveAll(e.binDir); err == nil {
				fmt.Fprintf(w, "deleted %s, no other service runs from it\n", e.binDir)
			}
		}
	}
	return nil
}

// ownsBinDir reports whether binDir is san_vpn's own folder (Windows'
// Program Files\san_vpn), not a shared one like /usr/local/bin.
func (e *serviceEnv) ownsBinDir() bool {
	return strings.EqualFold(filepath.Base(e.binDir), "san_vpn")
}

func runServiceLogs(ctx context.Context, cmd *cli.Command) error {
	e := services()
	if err := e.m.Supported(); err != nil {
		return err
	}
	profile, err := serviceProfile(cmd, e)
	if err != nil {
		return err
	}
	return e.m.Logs(ctx, e.spec(profile), filepath.Join(e.dir(profile), "logs"), int(cmd.Int("lines")), cmd.Bool("follow"), cmd.Root().Writer)
}

func runServiceRun(ctx context.Context, cmd *cli.Command) error {
	e := services()
	profile := cmd.String("profile")
	if err := validServiceProfile(profile); err != nil {
		return err
	}
	return runAsService(ctx, e, profile)
}

// serveProfile is what the service does: `up` from the service's folder,
// with the settings install chose, until ctx ends.
func serveProfile(ctx context.Context, e *serviceEnv, profile string, log *slog.Logger) error {
	sdir := e.dir(profile)
	var sc serviceConfig
	if err := state.Load(filepath.Join(sdir, serviceFile), &sc); err != nil {
		return fmt.Errorf("the service's settings: %w; run san_vpn service install%s again", err, profileArg(profile))
	}
	var cfg node.Config
	if err := state.Load(filepath.Join(sdir, state.NodeFile), &cfg); err != nil {
		return fmt.Errorf("the service's membership: %w; run san_vpn service install%s again", err, profileArg(profile))
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	return member.Run(ctx, &cfg, member.Options{
		Dir:        sdir,
		Profile:    profile,
		Interface:  sc.Interface,
		MTU:        sc.MTU,
		NoFirewall: sc.NoFirewall,
		NoDNS:      sc.NoDNS,
	}, log)
}

// serviceLevel is the log level a service's settings ask for.
func serviceLevel(e *serviceEnv, profile string) slog.Level {
	var sc serviceConfig
	var level slog.Level
	if state.Load(filepath.Join(e.dir(profile), serviceFile), &sc) == nil {
		_ = level.UnmarshalText([]byte(sc.LogLevel))
	}
	return level
}
