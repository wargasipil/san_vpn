//go:build linux

package mobile

import (
	"fmt"

	"golang.zx2c4.com/wireguard/tun"
)

// tunFromFD wraps the tunnel Android made. Unmonitored: Android owns the
// interface, so no netlink watch for its MTU or its going away.
func tunFromFD(fd int) (tun.Device, error) {
	dev, _, err := tun.CreateUnmonitoredTUNFromFD(fd)
	if err != nil {
		return nil, fmt.Errorf("open the tunnel (fd %d): %w", fd, err)
	}
	return dev, nil
}
