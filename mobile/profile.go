package mobile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// ProfileFile is the membership's file in the app's data folder.
const ProfileFile = "profile.json"

// KeySize is the length of the key that seals the private key: AES-256.
const KeySize = 32

// profile is a membership as the phone keeps it: node.Config without the
// private key in the clear, plus the app's settings.
type profile struct {
	// Name is the member's name on the network, as the relay gave it.
	Name string `json:"name"`
	// Label is the app's own name for the phone, when it chose one.
	Label    string            `json:"label,omitempty"`
	IP       netip.Addr        `json:"ip"`
	Network  netip.Prefix      `json:"network"`
	RelayURL string            `json:"relay_url"`
	RelayKey wire.Key          `json:"relay_key"`
	Headers  map[string]string `json:"headers,omitempty"`
	// PublicKey is the WireGuard key's public half; SealedKey is the
	// private half, AES-256-GCM sealed with the app's key (nonce first).
	PublicKey wire.Key `json:"public_key"`
	SealedKey []byte   `json:"sealed_key"`
	// Domain is the members' domain, as the last member list named it.
	Domain string `json:"domain,omitempty"`
	// DNS is the names setting (SetDNS); Idle and IdlePoll on demand's
	// (SetIdle), in seconds, 0 for always connected and the default poll.
	DNS      bool      `json:"dns"`
	Idle     int       `json:"idle_seconds,omitempty"`
	IdlePoll int       `json:"idle_poll_seconds,omitempty"`
	Joined   time.Time `json:"joined"`
}

func newProfile(cfg *node.Config, label string, key []byte) (*profile, error) {
	s, err := newSealer(key)
	if err != nil {
		return nil, err
	}
	pub := cfg.PrivateKey.Public()
	sealed, err := s.seal(cfg.PrivateKey[:], pub)
	if err != nil {
		return nil, err
	}
	return &profile{
		Name: cfg.Name, Label: label, IP: cfg.IP, Network: cfg.Network,
		RelayURL: cfg.RelayURL, RelayKey: cfg.RelayKey, Headers: cfg.Headers,
		PublicKey: pub, SealedKey: sealed,
		Domain: wire.DefaultDomain, DNS: true, Joined: time.Now().UTC(),
	}, nil
}

// config unseals the private key and gives the node's config.
func (p *profile) config(key []byte) (*node.Config, error) {
	s, err := newSealer(key)
	if err != nil {
		return nil, err
	}
	raw, err := s.open(p.SealedKey, p.PublicKey)
	if err != nil {
		return nil, err
	}
	var priv wire.Key
	if len(raw) != len(priv) {
		return nil, errors.New("the sealed private key has the wrong length")
	}
	copy(priv[:], raw)
	clear(raw)
	if priv.Public() != p.PublicKey {
		return nil, errors.New("the sealed private key does not match the profile's public key")
	}
	cfg := &node.Config{
		Name: p.Name, PrivateKey: priv, IP: p.IP, Network: p.Network,
		RelayURL: p.RelayURL, RelayKey: p.RelayKey, Headers: p.Headers,
	}
	return cfg, cfg.Validate()
}

// view is the profile as the app sees it: no key, sealed or not, and what
// it needs to build the tunnel.
func (p *profile) view() string {
	v := struct {
		Name      string       `json:"name"`
		Label     string       `json:"label,omitempty"`
		FQDN      string       `json:"fqdn"`
		IP        netip.Addr   `json:"ip"`
		PrefixLen int          `json:"prefix_len"`
		Network   netip.Prefix `json:"network"`
		Relay     string       `json:"relay"`
		PublicKey wire.Key     `json:"public_key"`
		Domain    string       `json:"domain"`
		DNS       bool         `json:"dns"`
		DNSServer netip.Addr   `json:"dns_server,omitzero"`
		Idle      int          `json:"idle_seconds"`
		MTU       int          `json:"mtu"`
		Joined    time.Time    `json:"joined"`
	}{
		Name: p.Name, Label: p.Label, FQDN: p.Name + "." + p.domain(), IP: p.IP, PrefixLen: p.Network.Bits(),
		Network: p.Network, Relay: p.RelayURL, PublicKey: p.PublicKey, Domain: p.domain(), DNS: p.DNS,
		Idle: p.Idle, MTU: MTU, Joined: p.Joined,
	}
	if p.DNS {
		v.DNSServer = dnsServer(p.Network)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (p *profile) domain() string {
	if p.Domain == "" {
		return wire.DefaultDomain
	}
	return p.Domain
}

func profilePath(dataDir string) (string, error) {
	if dataDir == "" {
		return "", errors.New("no data folder given")
	}
	return filepath.Join(dataDir, ProfileFile), nil
}

func loadProfile(dataDir string) (*profile, error) {
	path, err := profilePath(dataDir)
	if err != nil {
		return nil, err
	}
	var p profile
	if err := state.Load(path, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (p *profile) save(dataDir string) error {
	path, err := profilePath(dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	return state.Save(path, p)
}

func removeProfile(dataDir string) error {
	path, err := profilePath(dataDir)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// sealer seals the private key with the app's key. The public key is the
// additional data, so a sealed key moved to another profile fails to open.
type sealer struct{ aead cipher.AEAD }

func newSealer(key []byte) (*sealer, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("the key that seals the private key must be %d bytes, not %d", KeySize, len(key))
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &sealer{a}, nil
}

func ad(pub wire.Key) []byte { return []byte("san_vpn mobile private key v1 " + pub.String()) }

func (s *sealer) seal(plain []byte, pub wire.Key) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, ad(pub)), nil
}

func (s *sealer) open(sealed []byte, pub wire.Key) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("the sealed private key is damaged")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], ad(pub))
	if err != nil {
		return nil, errors.New("cannot open the private key: wrong key (was the app's Keystore key replaced?)")
	}
	return plain, nil
}
