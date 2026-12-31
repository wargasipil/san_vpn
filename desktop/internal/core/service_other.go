//go:build !windows

package core

// ServiceName is the service `san_vpn service install` makes for profile on
// Windows; the app runs on Windows only.
func ServiceName(profile string) string { return "san_vpn-" + profile }

// serviceActive finds no service: the desktop app runs on Windows only.
func serviceActive(string) (bool, error) { return false, nil }
