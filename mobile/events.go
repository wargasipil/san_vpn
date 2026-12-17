package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// trafficEvery is how often the "traffic" event may come while bytes move.
const trafficEvery = 2 * time.Second

// statusView is Status's JSON.
type statusView struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// From the profile; empty before joining.
	Name    string       `json:"name,omitempty"`
	IP      netip.Addr   `json:"ip,omitzero"`
	Network netip.Prefix `json:"network,omitzero"`
	Relay   string       `json:"relay,omitempty"`
	// While up.
	Since        time.Time  `json:"since,omitzero"`
	IdleSeconds  int        `json:"idle_seconds,omitempty"`
	AsleepSince  time.Time  `json:"asleep_since,omitzero"`
	LastActivity time.Time  `json:"last_activity,omitzero"`
	Domain       string     `json:"domain,omitempty"`
	DNSServer    netip.Addr `json:"dns_server,omitzero"`
	Members      int        `json:"members"`
	Online       int        `json:"online"`
	RxBytes      uint64     `json:"rx_bytes"`
	TxBytes      uint64     `json:"tx_bytes"`
}

// memberView is one entry of Members's JSON.
type memberView struct {
	Name          string     `json:"name"`
	FQDN          string     `json:"fqdn"`
	IP            netip.Addr `json:"ip"`
	Self          bool       `json:"self,omitempty"`
	Online        bool       `json:"online"`
	Asleep        bool       `json:"asleep,omitempty"`
	LastHandshake time.Time  `json:"last_handshake,omitzero"`
	RxBytes       uint64     `json:"rx_bytes"`
	TxBytes       uint64     `json:"tx_bytes"`
}

// Status is the connection now, as JSON: state (StateStopped and the
// rest), error, the phone's name, ip, network and relay, and while up the
// members online and the traffic totals.
func Status() string {
	mu.Lock()
	r, d := run, dir
	mu.Unlock()
	var v statusView
	if r == nil {
		v.State = StateStopped
		if d != "" {
			if p, err := loadProfile(d); err == nil {
				v.Name, v.IP, v.Network, v.Relay = p.Name, p.IP, p.Network, p.RelayURL
			}
		}
	} else {
		v = statusOf(r.node.Status())
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func statusOf(st node.Status) statusView {
	v := statusView{
		Name: st.Name, IP: st.IP, Network: st.Network, Relay: st.Relay, Error: st.LastError,
		IdleSeconds: int(st.Idle / time.Second), LastActivity: st.LastActivity,
		Domain: st.Domain, DNSServer: st.DNS, Members: len(st.Peers),
	}
	switch {
	case st.Asleep:
		v.State, v.AsleepSince = StateAsleep, st.AsleepSince
	case st.Connected:
		v.State, v.Since = StateConnected, st.Since
	case st.LastError != "":
		v.State = StateDisconnected
	default:
		v.State = StateConnecting
	}
	for _, p := range st.Peers {
		if p.Online {
			v.Online++
		}
		v.RxBytes += p.RxBytes
		v.TxBytes += p.TxBytes
	}
	return v
}

// Members is the network's members as JSON, this phone first ("self":
// true), then the others in the relay's order: name, fqdn (office.vpn), ip,
// online (connected to the relay now), asleep (on demand, wakes when
// called), last_handshake (WireGuard's proof the path works end to end)
// and the bytes each way. An empty list while not up.
func Members() string {
	mu.Lock()
	r := run
	mu.Unlock()
	if r == nil {
		return "[]"
	}
	b, _ := json.Marshal(membersOf(r.node.Status(), r.prof))
	return string(b)
}

func membersOf(st node.Status, p *profile) []memberView {
	domain := st.Domain
	if domain == "" {
		domain = p.domain()
	}
	out := []memberView{{Name: st.Name, FQDN: st.Name + "." + domain, IP: st.IP, Self: true, Online: st.Connected}}
	for _, m := range st.Peers {
		out = append(out, memberView{
			Name: m.Name, FQDN: m.Name + "." + domain, IP: m.IP, Online: m.Online, Asleep: m.Asleep,
			LastHandshake: m.LastHandshake, RxBytes: m.RxBytes, TxBytes: m.TxBytes,
		})
	}
	return out
}

// watcher turns the node's changes into events.
type watcher struct {
	r       *running
	changed chan struct{}

	state, members string
	rx, tx         uint64
	domain         string // the members' domain the profile file holds
}

func newWatcher(r *running) *watcher {
	return &watcher{r: r, changed: make(chan struct{}, 1), domain: r.prof.Domain}
}

// poke is node.Options.OnChange: it must not block.
func (w *watcher) poke() {
	select {
	case w.changed <- struct{}{}:
	default:
	}
}

func (w *watcher) loop(ctx context.Context) {
	t := time.NewTicker(trafficEvery)
	defer t.Stop()
	for {
		if w.r.node != nil {
			w.check(w.r.node.Status())
		}
		select {
		case <-ctx.Done():
			return
		case <-w.changed:
		case <-t.C:
		}
	}
}

func (w *watcher) check(st node.Status) {
	v := statusOf(st)
	if s := stateJSON(v.State, v.Error); s != w.state {
		w.state = s
		emit("state", s)
	}
	ms := membersOf(st, w.r.prof)
	// Traffic moves every second; a member list event is for who is there.
	var key strings.Builder
	for _, m := range ms {
		fmt.Fprintf(&key, "%s|%s|%v|%v;", m.Name, m.IP, m.Online, m.Asleep)
	}
	if k := key.String(); k != w.members {
		w.members = k
		b, _ := json.Marshal(ms)
		emit("members", string(b))
	}
	if v.RxBytes != w.rx || v.TxBytes != w.tx {
		w.rx, w.tx = v.RxBytes, v.TxBytes
		emit("traffic", fmt.Sprintf(`{"rx_bytes":%d,"tx_bytes":%d}`, v.RxBytes, v.TxBytes))
	}
	// Remember the members' domain, so names in it are kept from the
	// upstream servers before the next start's first member list.
	if st.Domain != "" && st.Domain != w.domain && wire.ValidDomain(st.Domain) == nil {
		w.domain = st.Domain
		if p, err := loadProfile(w.r.dir); err == nil {
			p.Domain = st.Domain
			_ = p.save(w.r.dir)
		}
	}
}

// eventLog is a slog.Handler that sends records as "log" events.
type eventLog struct {
	level slog.Level
	attrs []slog.Attr
}

func (h *eventLog) Enabled(_ context.Context, l slog.Level) bool { return l >= h.level }

func (h *eventLog) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	msg, _ := json.Marshal(struct {
		Level   string `json:"level"`
		Message string `json:"message"`
	}{strings.ToLower(r.Level.String()), b.String()})
	emit("log", string(msg))
	return nil
}

func (h *eventLog) WithAttrs(as []slog.Attr) slog.Handler {
	return &eventLog{level: h.level, attrs: append(append([]slog.Attr(nil), h.attrs...), as...)}
}

func (h *eventLog) WithGroup(string) slog.Handler { return h }
