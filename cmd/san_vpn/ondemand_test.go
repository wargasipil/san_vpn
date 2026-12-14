package main

import (
	"context"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/state"
)

// up's on-demand flags: --idle sets it, --on-demand turns it on at the default
// or off, --idle-poll sets the poll, and up keeps what changed for the next
// start. Without a flag, the profile keeps what it had.
func TestUpOnDemandFlags(t *testing.T) {
	apply := func(cfg node.Config, args ...string) (node.Config, bool, error) {
		var changed bool
		cmd := upCommand()
		cmd.Action = func(_ context.Context, c *cli.Command) error {
			var err error
			changed, err = onDemandFlags(c, &cfg)
			return err
		}
		err := cmd.Run(context.Background(), append([]string{"up"}, args...))
		return cfg, changed, err
	}
	five := node.Duration(5 * time.Minute)
	for _, c := range []struct {
		args       []string
		had        node.Config
		idle, poll node.Duration
		changed    bool
		err        string
	}{
		{args: nil, idle: 0, changed: false},
		{args: nil, had: node.Config{Idle: five}, idle: five, changed: false},
		{args: []string{"--idle", "5m"}, idle: five, changed: true},
		{args: []string{"--idle", "10m"}, had: node.Config{Idle: five}, idle: node.Duration(10 * time.Minute), changed: true},
		{args: []string{"--idle", "0"}, had: node.Config{Idle: five}, idle: 0, changed: true},
		{args: []string{"--on-demand"}, idle: five, changed: true},
		{args: []string{"--on-demand"}, had: node.Config{Idle: node.Duration(time.Hour)}, idle: node.Duration(time.Hour), changed: false},
		{args: []string{"--on-demand=false"}, had: node.Config{Idle: five}, idle: 0, changed: true},
		{args: []string{"--idle-poll", "30s"}, had: node.Config{Idle: five}, idle: five, poll: node.Duration(30 * time.Second), changed: true},
		{args: []string{"--idle", "10s"}, err: "at least 30s"},
		{args: []string{"--idle-poll", "100ms"}, err: "between 1s and 10m0s"},
		{args: []string{"--idle", "5m", "--on-demand=false"}, err: "disagree"},
	} {
		got, changed, err := apply(c.had, c.args...)
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("up %v: %v, want an error with %q", c.args, err, c.err)
			}
		case err != nil:
			t.Errorf("up %v: %v", c.args, err)
		case got.Idle != c.idle || got.IdlePoll != c.poll || changed != c.changed:
			t.Errorf("up %v from %+v: idle %s poll %s changed %v; want %s %s %v", c.args, c.had,
				time.Duration(got.Idle), time.Duration(got.IdlePoll), changed, time.Duration(c.idle), time.Duration(c.poll), c.changed)
		}
	}
}

// The node's file keeps the setting readably, and an older file without it
// loads as always connected.
func TestNodeFileKeepsIdle(t *testing.T) {
	path := filepath.Join(t.TempDir(), state.NodeFile)
	if err := state.Save(path, &node.Config{Name: "home", Idle: node.Duration(5 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	var back node.Config
	if err := state.Load(path, &back); err != nil || back.Idle != node.Duration(5*time.Minute) || back.IdlePoll != 0 {
		t.Fatalf("loaded %+v, %v", back, err)
	}
	if err := state.Save(path, &node.Config{Name: "old"}); err != nil {
		t.Fatal(err)
	}
	var old node.Config
	if err := state.Load(path, &old); err != nil || old.Idle != 0 {
		t.Fatalf("loaded %+v, %v", old, err)
	}
}

// status says when this machine sleeps, and which peers do.
func TestStatusOnDemand(t *testing.T) {
	dir := t.TempDir()
	pdir := state.ProfileDir(dir, state.DefaultProfile)
	if err := state.EnsureDir(pdir, false); err != nil {
		t.Fatal(err)
	}
	cfg := node.Config{Name: "home", IP: netip.MustParseAddr("10.77.0.2"), Network: netip.MustParsePrefix("10.77.0.0/24")}
	if err := state.Save(filepath.Join(pdir, state.NodeFile), &cfg); err != nil {
		t.Fatal(err)
	}
	st := node.Status{
		Updated: time.Now(), Name: "home", IP: cfg.IP, Network: cfg.Network, Relay: "https://relay.example",
		Idle: 5 * time.Minute, Asleep: true, AsleepSince: time.Now().Add(-3 * time.Minute), LastActivity: time.Now().Add(-8 * time.Minute),
		Peers: []node.PeerStatus{
			{Name: "office", IP: netip.MustParseAddr("10.77.0.1"), Online: true},
			{Name: "laptop", IP: netip.MustParseAddr("10.77.0.3"), Asleep: true},
			{Name: "vps", IP: netip.MustParseAddr("10.77.0.4")},
		},
	}
	save := func() {
		if err := state.Save(filepath.Join(pdir, state.StatusFile), &st); err != nil {
			t.Fatal(err)
		}
	}
	save()
	out := mustRun(t, "--state", dir, "status")
	for _, want := range []string{"asleep (on demand) for 3m0s", "https://relay.example", "office  10.77.0.1  online", "laptop  10.77.0.3  asleep", "vps     10.77.0.4  offline"} {
		if !strings.Contains(out, want) {
			t.Errorf("asleep status lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "NOT connected") {
		t.Errorf("a sleeping machine is shown as broken:\n%s", out)
	}

	st.Asleep, st.AsleepSince, st.Connected, st.Since, st.LastActivity = false, time.Time{}, true, time.Now().Add(-time.Minute), time.Now().Add(-20*time.Second)
	save()
	out = mustRun(t, "--state", dir, "status")
	if !strings.Contains(out, "connected to https://relay.example") || !strings.Contains(out, "on demand: sleeps after 5m0s without traffic; last traffic 20s ago") {
		t.Errorf("awake on-demand status:\n%s", out)
	}
}

// cloudrun deploy's --on-demand: absent keeps what the relay recorded,
// present picks either way.
func TestCloudRunDeployOnDemandFlag(t *testing.T) {
	var deploy *cli.Command
	for _, c := range cloudrunCommand().Commands {
		if c.Name == "deploy" {
			deploy = c
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "keep"},
		{[]string{"--on-demand"}, "true"},
		{[]string{"--on-demand=false"}, "false"},
		{[]string{"--on-demand", "--dry-run"}, "true"},
	} {
		var got *bool
		deploy.Action = func(_ context.Context, cmd *cli.Command) error { got = onDemandOption(cmd); return nil }
		if err := deploy.Run(context.Background(), append([]string{"deploy"}, c.args...)); err != nil {
			t.Fatal(err)
		}
		s := "keep"
		if got != nil {
			s = map[bool]string{true: "true", false: "false"}[*got]
		}
		if s != c.want {
			t.Errorf("deploy %v: %s, want %s", c.args, s, c.want)
		}
	}
}
