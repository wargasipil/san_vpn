//go:build !linux

package mobile

import (
	"errors"

	"golang.zx2c4.com/wireguard/tun"
)

// tunFromFD is Android's (linux) only; elsewhere the package builds for its
// tests, which bring their own tunnel.
func tunFromFD(int) (tun.Device, error) {
	return nil, errors.New("a tunnel from a file descriptor needs Android or Linux")
}
