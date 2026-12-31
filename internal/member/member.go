// Package member brings a membership up on this machine and keeps it there:
// the tunnel interface, its address, the firewall rule, the members' names
// and the node itself, until told to stop. The CLI's `up`, the boot service
// and the desktop app all bring a membership up through Run, so they behave
// the same and keep the same status file.
package member

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
)

// StaleAfter is how old the status file may be before the process that
// wrote it is presumed dead; a running member rewrites it every two seconds.
const StaleAfter = 10 * time.Second

// Options are how a membership is brought up.
type Options struct {
	// Dir holds the membership's node.json; status.json is kept beside it.
	Dir        string
	Profile    string
	Interface  string
	MTU        int
	NoFirewall bool
	NoDNS      bool
	// OnStatus, when set, gets each status Run writes to status.json, right
	// after it is written: every two seconds, and at once on a change. The
	// desktop app shows it live from there. It must not block.
	OnStatus func(node.Status)
}

// Run puts the membership cfg on the network and keeps it there until ctx
// ends, then takes down everything it put in place: the tunnel interface,
// the firewall rule and the name resolution. It needs an administrator.
func Run(ctx context.Context, cfg *node.Config, o Options, log *slog.Logger) error {
	if cfg.Idle > 0 {
		log.Info("on demand: the relay connection closes when idle and opens when needed", "idle", time.Duration(cfg.Idle), "poll", pollOf(cfg))
	}
	mtu := o.MTU

	dev, err := osnet.Create(o.Interface, mtu, cfg.PrivateKey.Public())
	if err != nil {
		return err
	}
	changed := make(chan struct{}, 1)
	namesChanged := make(chan struct{}, 1)
	withNames := !o.NoDNS
	n, err := node.New(node.Options{Config: cfg, TUN: dev, Log: log, Names: withNames, Idle: time.Duration(cfg.Idle), Poll: time.Duration(cfg.IdlePoll), OnChange: func() {
		poke(changed)
		poke(namesChanged)
	}})
	if err != nil {
		_ = dev.Close()
		return err
	}
	if err := osnet.Configure(dev, cfg.Prefix(), mtu); err != nil {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_ = n.Run(cancelled) // closes the device
		return err
	}
	if !o.NoFirewall {
		if err := osnet.AllowInbound(o.Interface, cfg.Network, cfg.IP); err != nil {
			log.Warn("other members may not reach this machine", "err", err)
		}
		defer func() {
			if err := osnet.RemoveInbound(o.Interface); err != nil {
				log.Warn("firewall", "err", err)
			}
		}()
	}
	log.Info("san_vpn up", "name", cfg.Name, "address", cfg.Prefix(), "interface", o.Interface, "profile", o.Profile)

	statusPath := filepath.Join(o.Dir, state.StatusFile)
	// The status writer stops, and is waited for, before status.json is
	// removed: a write after the removal would leave a fresh file behind,
	// and `up` would take this member for still running.
	statusCtx, stopStatus := context.WithCancel(ctx)
	statusDone := make(chan struct{})
	go func() {
		defer close(statusDone)
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			st := n.Status()
			if err := state.Save(statusPath, st); err != nil {
				log.Debug("write status", "err", err)
			}
			if o.OnStatus != nil {
				o.OnStatus(st)
			}
			select {
			case <-statusCtx.Done():
				return
			case <-t.C:
			case <-changed: // connected, disconnected, new members: show it now
			}
		}
	}()

	runCtx, stopped := context.WithCancel(ctx)
	namesDone := make(chan struct{})
	var osNames *osnet.Names
	if withNames {
		ifname, _ := dev.Name()
		osNames = &osnet.Names{Interface: ifname}
		go func() { defer close(namesDone); keepNames(runCtx, n, osNames, namesChanged, log) }()
	} else {
		close(namesDone)
	}
	err = n.Run(runCtx)
	stopped()
	<-namesDone
	if osNames != nil {
		if err := osNames.Clear(); err != nil {
			log.Warn("names", "err", err)
		}
	}
	stopStatus()
	<-statusDone
	_ = os.Remove(statusPath)
	return err
}

// Status reads the status a running member keeps in a profile's directory
// pdir, and says whether it is fresh: whether a member is running on that
// profile.
func Status(pdir string) (node.Status, bool) {
	var st node.Status
	if err := state.Load(filepath.Join(pdir, state.StatusFile), &st); err != nil {
		return st, false
	}
	return st, time.Since(st.Updated) <= StaleAfter
}

// Running is the profile of the node directory dir that a member is running
// on, if any.
func Running(dir string) (string, node.Status, bool) {
	names, _ := state.Profiles(dir)
	for _, name := range names {
		if st, ok := Status(state.ProfileDir(dir, name)); ok {
			return name, st, true
		}
	}
	return "", node.Status{}, false
}

// pollOf is how often a sleeping node with cfg polls.
func pollOf(cfg *node.Config) time.Duration {
	if cfg.IdlePoll > 0 {
		return time.Duration(cfg.IdlePoll)
	}
	return node.DefaultPoll
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// keepNames points this machine's lookups of the members' names at the node,
// and keeps them current as members come and go, until ctx ends.
func keepNames(ctx context.Context, n *node.Node, on *osnet.Names, changed <-chan struct{}, log *slog.Logger) {
	said := false
	for {
		if t := n.Names(); t != nil {
			how, err := on.Set(t)
			switch {
			case err != nil:
				log.Warn("this machine may not resolve the members' names", "err", err)
			case how != "" && !said:
				said = true
				log.Info("members' names resolve", "domain", t.Domain, "dns", t.Server, "via", how)
			case how != "":
				log.Debug("members' names updated", "via", how)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}
