package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// This file holds what the two service managers are told, as plain data, so
// the tests check it on any machine: systemd's unit file, and the settings a
// Windows service is registered with.

// unitName is systemd's template unit; each profile is an instance of it,
// san_vpn@home.
const unitName = "san_vpn@.service"

// renderUnit is the template unit every member service runs from. The
// profile is the instance name, %i, which profile names keep safe: lowercase
// letters, digits and hyphens.
func renderUnit(exe string) string {
	return `# Written by san_vpn service install; san_vpn service uninstall removes it.
[Unit]
Description=San VPN (%i)
Documentation=https://github.com/wargasipil/san_vpn
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
ExecStart=` + exe + ` service run --profile %i
Restart=always
RestartSec=5
# up takes its tunnel and names down on SIGTERM.
KillSignal=SIGTERM
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
`
}

// winSettings is how a member service is registered with Windows.
type winSettings struct {
	DisplayName      string
	Description      string
	BinaryPath       string // the command line the service manager runs
	AutoStart        bool
	DelayedAutoStart bool
	// Dependencies start first: the network stack.
	Dependencies []string
	// Recovery is what Windows does after each failure; the last step
	// repeats for every failure after it, until ResetPeriod passes without one.
	Recovery    []time.Duration // restart after each delay
	ResetPeriod time.Duration
	// RecoverOnNonCrash restarts the service when it stops with an error,
	// not only when it crashes.
	RecoverOnNonCrash bool
}

// windowsSettings: start at boot (delayed, so the network is up first),
// restart on failure three times quickly, then every minute.
func windowsSettings(spec svcSpec) winSettings {
	return winSettings{
		DisplayName:       spec.Display,
		Description:       spec.Description,
		BinaryPath:        commandLine(spec.Exe, spec.Args...),
		AutoStart:         true,
		DelayedAutoStart:  true,
		Dependencies:      []string{"Nsi", "Tcpip"},
		Recovery:          []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second, time.Minute},
		ResetPeriod:       24 * time.Hour,
		RecoverOnNonCrash: true,
	}
}

// commandLine quotes what needs quoting, as Windows reads a command line.
func commandLine(exe string, args ...string) string {
	q := func(s string) string {
		if s != "" && !strings.ContainsAny(s, " \t\"") {
			return s
		}
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	parts := []string{q(exe)}
	for _, a := range args {
		parts = append(parts, q(a))
	}
	return strings.Join(parts, " ")
}

// binaryVersion asks the binary at path its version: "v0.7.0", "" when it
// does not say.
func binaryVersion(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return ""
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "san_vpn version ")
	if !ok {
		return ""
	}
	return v
}

// ------------------------------------------------------------------ systemd ---

// systemdManager runs member services as instances of the template unit.
type systemdManager struct {
	unitDir string // /etc/systemd/system
	// booted reports whether systemd runs this machine.
	booted func() bool
	// run runs a command, its output to w.
	run func(ctx context.Context, w io.Writer, name string, args ...string) error
}

func newSystemd() *systemdManager {
	return &systemdManager{
		unitDir: "/etc/systemd/system",
		booted: func() bool {
			fi, err := os.Stat("/run/systemd/system")
			return err == nil && fi.IsDir()
		},
		run: func(ctx context.Context, w io.Writer, name string, args ...string) error {
			c := exec.CommandContext(ctx, name, args...)
			c.Stdout, c.Stderr = w, w
			return c.Run()
		},
	}
}

func (s *systemdManager) out(args ...string) (string, error) {
	var b bytes.Buffer
	err := s.run(context.Background(), &b, "systemctl", args...)
	if err != nil {
		return b.String(), fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(b.String()))
	}
	return b.String(), nil
}

func (s *systemdManager) Supported() error {
	if !s.booted() {
		return errors.New("san_vpn service needs systemd, and this machine does not run it (no /run/systemd/system); start `san_vpn up` from your init system instead")
	}
	return nil
}

func (s *systemdManager) State(name string) (svcState, error) {
	out, err := s.out("show", name, "--property=LoadState,ActiveState,UnitFileState")
	if err != nil {
		return "", err
	}
	p := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok {
			p[k] = v
		}
	}
	active := p["ActiveState"]
	enabled := strings.HasPrefix(p["UnitFileState"], "enabled")
	if p["LoadState"] == "not-found" || (!enabled && (active == "inactive" || active == "")) {
		return svcNotInstalled, nil
	}
	switch active {
	case "active", "reloading":
		return svcRunning, nil
	case "activating":
		return svcStarting, nil
	case "deactivating":
		return svcStopping, nil
	case "failed":
		return svcFailed, nil
	default:
		return svcStopped, nil
	}
}

func (s *systemdManager) Install(spec svcSpec) error {
	path := filepath.Join(s.unitDir, unitName)
	want := renderUnit(spec.Exe)
	if have, err := os.ReadFile(path); err != nil || string(have) != want {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
		if _, err := s.out("daemon-reload"); err != nil {
			return err
		}
	}
	_, err := s.out("enable", spec.Name)
	return err
}

func (s *systemdManager) Uninstall(name string, last bool) error {
	if _, err := s.out("disable", name); err != nil {
		return err
	}
	_, _ = s.out("reset-failed", name)
	if last {
		if err := os.Remove(filepath.Join(s.unitDir, unitName)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		_, err := s.out("daemon-reload")
		return err
	}
	return nil
}

func (s *systemdManager) Start(name string) error {
	_, err := s.out("start", name)
	return err
}

func (s *systemdManager) Stop(name string) error {
	_, err := s.out("stop", name)
	return err
}

func (s *systemdManager) Logs(ctx context.Context, spec svcSpec, _ string, lines int, follow bool, w io.Writer) error {
	args := []string{"-u", spec.Name, "-n", fmt.Sprint(lines), "--no-pager", "-o", "short-iso"}
	if follow {
		args = append(args, "-f")
	}
	err := s.run(ctx, w, "journalctl", args...)
	if ctx.Err() != nil {
		return nil // Ctrl+C ends -f
	}
	return err
}
