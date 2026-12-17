//go:build linux

package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/wargasipil/san_vpn/internal/osnet"
	"github.com/wargasipil/san_vpn/internal/state"
)

func platformServices() *serviceEnv {
	return &serviceEnv{
		m:         newSystemd(),
		root:      "/etc/san_vpn",
		binDir:    "/usr/local/bin",
		binName:   "san_vpn",
		name:      func(profile string) string { return "san_vpn@" + profile },
		secure:    func(dir string) error { return state.EnsureDir(dir, true) },
		elevated:  osnet.Elevated,
		exe:       os.Executable,
		versionOf: binaryVersion,
	}
}

// runAsService runs profile's service. systemd stops it with SIGTERM, which
// ends ctx; its log goes to the journal through stderr.
func runAsService(ctx context.Context, e *serviceEnv, profile string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: serviceLevel(e, profile)}))
	return serveProfile(ctx, e, profile, log)
}
