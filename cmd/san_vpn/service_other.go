//go:build !linux && !windows

package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/wargasipil/san_vpn/internal/osnet"
)

var errNoServices = errors.New("san_vpn service runs on Windows and Linux (systemd) only")

type noServices struct{}

func (noServices) Supported() error               { return errNoServices }
func (noServices) State(string) (svcState, error) { return svcNotInstalled, nil }
func (noServices) Install(svcSpec) error          { return errNoServices }
func (noServices) Uninstall(string, bool) error   { return errNoServices }
func (noServices) Start(string) error             { return errNoServices }
func (noServices) Stop(string) error              { return errNoServices }
func (noServices) Logs(context.Context, svcSpec, string, int, bool, io.Writer) error {
	return errNoServices
}

func platformServices() *serviceEnv {
	return &serviceEnv{
		m:         noServices{},
		root:      "/etc/san_vpn",
		binDir:    "/usr/local/bin",
		binName:   "san_vpn",
		name:      func(profile string) string { return "san_vpn@" + profile },
		secure:    func(string) error { return errNoServices },
		elevated:  osnet.Elevated,
		exe:       os.Executable,
		versionOf: binaryVersion,
	}
}

func runAsService(context.Context, *serviceEnv, string) error { return errNoServices }
