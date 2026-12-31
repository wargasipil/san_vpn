//go:build windows

package main

import (
	"context"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/wargasipil/san_vpn/desktop/internal/core"
)

// StatusEvent carries a core.Status to the frontend each time the status
// changes.
const StatusEvent = "status"

// watchEvery is how often the app looks for changes made by other processes:
// `san_vpn up` starting or stopping, a profile switched in a terminal.
const watchEvery = 2 * time.Second

// VPN is the Wails service the frontend calls: core.Core's methods, and the
// status event.
type VPN struct {
	core *core.Core
	app  *application.App
}

// NewVPN makes the service around c.
func NewVPN(c *core.Core) *VPN { return &VPN{core: c} }

// ServiceStartup starts sending StatusEvent; it stops as the app quits.
func (v *VPN) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go v.core.Watch(ctx, watchEvery, func(st core.Status) {
		if v.app != nil {
			v.app.Event.Emit(StatusEvent, st)
		}
	})
	return nil
}

// ServiceShutdown takes the network down as the app quits: closing the
// window ends the tunnel.
func (v *VPN) ServiceShutdown() error { return v.core.Close() }

// Info reports the app's version, rights and node directory.
func (v *VPN) Info() core.Info { return v.core.Info() }

// Networks lists this machine's networks (the CLI's profiles).
func (v *VPN) Networks() ([]core.Network, error) { return v.core.Networks() }

// Use makes profile the one Connect brings up when none is named.
func (v *VPN) Use(profile string) error { return v.core.Use(profile) }

// Join trades an invite for membership, kept as profile (empty: the current
// one).
func (v *VPN) Join(ctx context.Context, invite, profile string) (core.Network, error) {
	return v.core.Join(ctx, invite, profile)
}

// Leave forgets this machine's membership of profile (empty: the current
// one).
func (v *VPN) Leave(profile string) error { return v.core.Leave(profile) }

// Connect brings profile's network up in this app (empty: the current one).
func (v *VPN) Connect(profile string) error { return v.core.Connect(profile) }

// Disconnect takes the network this app runs down.
func (v *VPN) Disconnect() error { return v.core.Disconnect() }

// Status is the connection now; StatusEvent sends each change.
func (v *VPN) Status() core.Status { return v.core.Status() }

// SetIdle sets profile's on-demand idle time in seconds; 0 stays connected.
func (v *VPN) SetIdle(profile string, seconds int) error { return v.core.SetIdle(profile, seconds) }

// SetNames turns the members' names (office.vpn) on or off for profile.
func (v *VPN) SetNames(profile string, on bool) error { return v.core.SetNames(profile, on) }

// PingRelay measures the round trip to profile's relay in milliseconds.
func (v *VPN) PingRelay(ctx context.Context, profile string) (int, error) {
	return v.core.PingRelay(ctx, profile)
}

// CheckUpdate compares this version with the latest release; it only
// reports, with the release page's URL.
func (v *VPN) CheckUpdate(ctx context.Context) (core.Update, error) { return v.core.CheckUpdate(ctx) }

// Logs returns the app's recent log lines, oldest first.
func (v *VPN) Logs() []string { return v.core.Logs() }
