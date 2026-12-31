//go:build windows

// Command san_vpn-desktop is San VPN's Windows app: a window that joins this
// machine to San VPN networks and brings one up in its own process, beside
// the `san_vpn` CLI and sharing its memberships. It asks for administrator
// rights when it opens (its manifest says requireAdministrator), and closing
// the window ends the tunnel.
//
// It builds on Windows only, as does vpn.go. Elsewhere Wails would need cgo
// with GTK and WebKit, so `go vet ./...` and `go test ./...` on Linux check
// internal/core alone; `GOOS=windows go vet ./...` covers this package too.
package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/wargasipil/san_vpn/desktop/internal/core"
)

// The frontend, built by `npm run build` in frontend/. A fresh clone holds
// only dist/.gitkeep, which keeps this embed (and go vet) working before the
// first build.
//
//go:embed all:frontend/dist
var assets embed.FS

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

func init() {
	// Typed for the binding generator, which writes it into the frontend's
	// event types.
	application.RegisterEvent[core.Status](StatusEvent)
}

func main() {
	vpn := NewVPN(core.New(core.Options{Version: version}))

	var window *application.WebviewWindow
	app := application.New(application.Options{
		Name:        "San VPN",
		Description: "Joins this machine to San VPN networks",
		Services:    []application.Service{application.NewService(vpn)},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// A second launch shows the window that is open already, rather
		// than a second app that would find the tunnel taken.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.wargasipil.sanvpn.desktop",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.UnMinimise()
					window.Show()
					window.Focus()
				}
			},
		},
	})
	vpn.app = app

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "San VPN",
		Width:            480,
		Height:           760,
		MinWidth:         420,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(255, 255, 255),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
