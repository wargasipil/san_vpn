package osnet

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/wargasipil/san_vpn/internal/names"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// DefaultName is the adapter name Windows shows in its network list.
const DefaultName = "san_vpn"

// mark names what `up` puts in place for one tunnel interface: its inbound
// firewall rule and the comment on its name resolution policy rule. The
// default interface keeps the plain name it always had; another interface
// (a second network run as a service beside the first) gets its own, so
// taking one tunnel down never removes the other's.
func mark(iface string) string {
	if iface == "" || iface == DefaultName {
		return "san_vpn"
	}
	return "san_vpn (" + iface + ")"
}

// wintunDLL is the Wintun driver library, from wintun.net, fetched and checked
// by build.ps1 / build.sh. Embedding it keeps san_vpn one file to copy.
//
//go:embed wintun/wintun.dll
var wintunDLL []byte

// Elevated reports whether we run as an elevated administrator, which
// creating an adapter and writing the node directory both need.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// Create makes (or reuses) the Wintun adapter.
//
// The adapter GUID is derived from the node's key, so it is the same on every
// start. Windows keys its network profiles by GUID: a fresh GUID each time
// would mean a new "Network 7, Network 8..." profile, each starting as Public.
func Create(name string, mtu int, key wire.Key) (tun.Device, error) {
	if err := installWintun(); err != nil {
		return nil, err
	}
	tun.WintunTunnelType = "san_vpn"
	sum := sha256.Sum256(append([]byte("san_vpn adapter\n"+name+"\n"), key[:]...))
	guid := windows.GUID{
		Data1: uint32(sum[0])<<24 | uint32(sum[1])<<16 | uint32(sum[2])<<8 | uint32(sum[3]),
		Data2: uint16(sum[4])<<8 | uint16(sum[5]),
		Data3: uint16(sum[6])<<8 | uint16(sum[7]),
	}
	copy(guid.Data4[:], sum[8:16])
	dev, err := tun.CreateTUNWithRequestedGUID(name, &guid, mtu)
	if err != nil {
		return nil, fmt.Errorf("create adapter %q: %w", name, err)
	}
	return dev, nil
}

// installWintun puts wintun.dll beside the executable, which is where the
// Wintun loader looks (besides System32).
func installWintun() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, wintunDLL) {
		return nil
	}
	if err := os.WriteFile(path, wintunDLL, 0o644); err != nil {
		return fmt.Errorf("install wintun.dll beside %s: %w", exe, err)
	}
	return nil
}

// Configure gives the adapter its address and the route to the overlay.
//
// The steps mirror wireguard-windows: routes, then addresses, then the
// interface row -- no router discovery, no duplicate address detection
// delay, the MTU.
func Configure(dev tun.Device, prefix netip.Prefix, mtu int) error {
	nt, ok := dev.(*tun.NativeTun)
	if !ok {
		return errors.New("configure: not a Wintun adapter")
	}
	luid := winipcfg.LUID(nt.LUID())
	family := winipcfg.AddressFamily(windows.AF_INET)

	route := &winipcfg.RouteData{Destination: prefix.Masked(), NextHop: netip.IPv4Unspecified(), Metric: 0}
	if err := luid.SetRoutesForFamily(family, []*winipcfg.RouteData{route}); err != nil {
		return fmt.Errorf("set route %s: %w", prefix.Masked(), err)
	}
	err := luid.SetIPAddressesForFamily(family, []netip.Prefix{prefix})
	if errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
		// A previous run's adapter that Windows has not finished tearing
		// down can still hold the address.
		cleanupStaleAddress(family, prefix.Addr())
		err = luid.SetIPAddressesForFamily(family, []netip.Prefix{prefix})
	}
	if err != nil {
		return fmt.Errorf("set address %s: %w", prefix, err)
	}

	ipif, err := luid.IPInterface(family)
	if err != nil {
		return err
	}
	ipif.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
	ipif.DadTransmits = 0
	ipif.ManagedAddressConfigurationSupported = false
	ipif.OtherStatefulConfigurationSupported = false
	ipif.NLMTU = uint32(mtu)
	if err := ipif.Set(); err != nil {
		return fmt.Errorf("set interface mtu: %w", err)
	}
	return nil
}

func cleanupStaleAddress(family winipcfg.AddressFamily, addr netip.Addr) {
	ifaces, err := winipcfg.GetAdaptersAddresses(family, winipcfg.GAAFlagDefault)
	if err != nil {
		return
	}
	for _, iface := range ifaces {
		if iface.OperStatus == winipcfg.IfOperStatusUp {
			continue
		}
		for a := iface.FirstUnicastAddress; a != nil; a = a.Next {
			if ip, _ := netip.AddrFromSlice(a.Address.IP()); ip.Unmap() == addr {
				_ = iface.LUID.DeleteIPAddress(netip.PrefixFrom(addr, int(a.OnLinkPrefixLength)))
			}
		}
	}
}

// removeNRPT drops every rule san_vpn added for one interface, including one
// a crashed `up` left. The rules are told apart by their comment, mark(iface).
func removeNRPT(iface string) string {
	return `Get-DnsClientNrptRule | Where-Object { $_.Comment -eq '` + mark(iface) + `' } | ForEach-Object { Remove-DnsClientNrptRule -Name $_.Name -Force }`
}

// Set sends this machine's lookups under t.Domain to t.Server, with a rule
// in the Name Resolution Policy Table. It says how when it changed anything.
//
// The rule is per domain, so every other name still goes to the DNS servers
// Windows had. Setting a DNS server on the adapter instead would not do:
// Windows may ask any adapter's servers, and take whichever answers first.
func (n *Names) Set(t *names.Table) (string, error) {
	if t == nil || !t.Server.IsValid() {
		return "", n.Clear()
	}
	want := t.Domain + " " + t.Server.String()
	if n.applied == want {
		return "", nil
	}
	// Recorded before trying, so that a rule that cannot be added is not
	// retried on every change of members; the error is logged once.
	n.applied = want
	script := removeNRPT(n.Interface) + "\n" +
		fmt.Sprintf("Add-DnsClientNrptRule -Namespace '.%s' -NameServers '%s' -Comment '%s'\n", t.Domain, t.Server, mark(n.Interface)) +
		"Clear-DnsClientCache"
	if err := powershell(script); err != nil {
		return "", fmt.Errorf("add a name resolution policy rule for .%s: %w", t.Domain, err)
	}
	return "a name resolution policy rule (Get-DnsClientNrptRule)", nil
}

// Clear removes the rule.
func (n *Names) Clear() error {
	if n.applied == "" {
		return nil
	}
	n.applied = ""
	if err := powershell(removeNRPT(n.Interface)); err != nil {
		return fmt.Errorf("remove the name resolution policy rule: %w", err)
	}
	return nil
}

// powershell runs script with Windows PowerShell, which every Windows since
// 8 has with the DnsClient module, by full path: `up` runs as administrator,
// and the PATH need not be trusted.
func powershell(script string) error {
	exe := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	if _, err := os.Stat(exe); err != nil {
		exe = "powershell.exe"
	}
	out, err := exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference = 'Stop'\n"+script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// AllowInbound lets the other members reach this machine.
//
// A new adapter lands in the Public firewall profile, which blocks inbound
// traffic -- even ping -- so a mesh that only dials out would look broken. The
// rule is scoped to traffic from the overlay to our own overlay address, so it
// opens nothing on any other network. Each tunnel interface has its own rule,
// which RemoveInbound takes away when the tunnel goes down.
func AllowInbound(iface string, network netip.Prefix, self netip.Addr) error {
	_ = RemoveInbound(iface)
	out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+mark(iface), "dir=in", "action=allow", "protocol=any", "profile=any",
		"localip="+self.String(), "remoteip="+network.Masked().String(),
		"description=san_vpn: traffic from the other members of the VPN").CombinedOutput()
	if err != nil {
		return fmt.Errorf("add firewall rule: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RemoveInbound takes away the rule AllowInbound added for iface. A rule that
// is not there is no error. netsh says "no rules match" in the language of
// Windows, so whether the rule exists is asked first, by exit code.
func RemoveInbound(iface string) error {
	if exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+mark(iface)).Run() != nil {
		return nil // no such rule
	}
	out, err := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+mark(iface)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove firewall rule %q: %v: %s", mark(iface), err, strings.TrimSpace(string(out)))
	}
	return nil
}
