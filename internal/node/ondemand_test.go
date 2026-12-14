package node_test

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
)

// On demand, end to end: real relay, real WireGuard on userspace stacks.
// The idle time and poll interval are cut to fractions of a second so the
// tests run quickly; nothing else differs from `up --idle`.

const (
	testIdle = 600 * time.Millisecond
	testPoll = 100 * time.Millisecond
)

// startOnDemand joins name and runs it on demand.
func startOnDemand(t *testing.T, ctx context.Context, r *testRelay, name string, log *slog.Logger) *testNode {
	t.Helper()
	cfg, err := node.Join(ctx, r.invite(t, name), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return startWith(t, ctx, node.Options{Config: cfg, Idle: testIdle, Poll: testPoll, Log: log})
}

func asleep(n *testNode) bool { return n.node.Status().Asleep }

func peerAsleep(n *testNode, name string) bool {
	for _, p := range n.node.Status().Peers {
		if p.Name == name {
			return p.Asleep && !p.Online
		}
	}
	return false
}

// An on-demand member with nothing to do closes its connection, and the
// others see it asleep, not offline. Renewals and member lists on the way do
// not keep it awake. When it has something to send, it wakes and the traffic
// goes through.
func TestOnDemandSleepsAndWakesToSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRelay(t, ctx)
	r.srv.SetSessionLimit(250 * time.Millisecond) // several renewals inside the idle time

	a := joinAndStart(t, ctx, r.invite(t, "a"))
	echo(t, a, 7000)
	b := startOnDemand(t, ctx, r, "b", nil)
	eventually(t, "a to see b", func() bool { return sees(a, "b", true) })
	if st := b.node.Status(); st.Idle != testIdle || st.Asleep || !st.Connected {
		t.Fatalf("b at the start: %+v", st)
	}

	eventually(t, "b to fall asleep", func() bool { return asleep(b) })
	st := b.node.Status()
	if st.Connected || st.AsleepSince.IsZero() || st.LastActivity.IsZero() {
		t.Fatalf("b asleep: %+v", st)
	}
	eventually(t, "a to see b asleep", func() bool { return peerAsleep(a, "b") })
	eventually(t, "b to poll", func() bool { return r.polls.Load() >= 3 })

	// b sends: it wakes, and the round trip completes.
	if err := roundTrip(ctx, b, a, 7000, "woken by my own traffic"); err != nil {
		t.Fatal(err)
	}
	if st := b.node.Status(); st.Asleep || !st.Connected {
		t.Fatalf("b after sending: %+v", st)
	}
	eventually(t, "a to see b online", func() bool { return sees(a, "b", true) })

	// And with nothing more to do, it sleeps again.
	eventually(t, "b to fall asleep again", func() bool { return asleep(b) })
}

// Another member's traffic wakes a sleeping one: the relay marks it wanted
// when it drops the packet, the sleeper's next poll says so, it connects,
// and the sender's next handshake attempt gets through. WireGuard retries
// its handshake every five seconds, so the woken member must stay awake
// longer than that: this test uses an idle time above it, as `up` does
// (its least is thirty seconds).
func TestOnDemandPeerTrafficWakes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRelay(t, ctx)

	a := joinAndStart(t, ctx, r.invite(t, "a"))
	cfg, err := node.Join(ctx, r.invite(t, "b"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := startWith(t, ctx, node.Options{Config: cfg, Idle: 6 * time.Second, Poll: testPoll})
	echo(t, b, 7000)
	eventually(t, "b to fall asleep", func() bool { return asleep(b) })
	connects := r.connects.Load()

	start := time.Now()
	if err := roundTripWithin(ctx, a, b, 7000, "wake up", 20*time.Second); err != nil {
		t.Fatal(err)
	}
	t.Logf("first round trip to a sleeping member took %s", time.Since(start).Round(time.Millisecond))
	if r.connects.Load() == connects {
		t.Fatal("b answered without connecting")
	}
	if st := b.node.Status(); st.Asleep || !st.Connected {
		t.Fatalf("b after a called: %+v", st)
	}
	// Awake, the next round trip is immediate.
	start = time.Now()
	if err := roundTrip(ctx, a, b, 7000, "again"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("a second round trip took %s", d)
	}
}

// A relay from before on demand has no poll endpoint. Nothing could wake a
// member that slept there, so it stays connected, says why once, and asks
// again only once per idle period -- it never reconnects in a loop.
func TestOnDemandOldRelayStaysConnected(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRelay(t, ctx)
	r.oldRelay.Store(true)
	logs := &records{}

	a := joinAndStart(t, ctx, r.invite(t, "a"))
	b := startOnDemand(t, ctx, r, "b", slog.New(logs))
	echo(t, b, 7000)
	eventually(t, "a to see b", func() bool { return sees(a, "b", true) })
	connects := r.connects.Load()

	time.Sleep(5 * testIdle)
	if st := b.node.Status(); st.Asleep || !st.Connected {
		t.Fatalf("b slept with a relay that cannot wake it: %+v", st)
	}
	if got := r.connects.Load(); got != connects {
		t.Fatalf("b reconnected %d times", got-connects)
	}
	if p := r.polls.Load(); p < 2 || p > 6 {
		t.Fatalf("%d polls in %s with a %s idle time: want about one per idle period", p, 5*testIdle, testIdle)
	}
	if n := logs.count("does not answer polls"); n != 1 {
		t.Fatalf("warned %d times, want once", n)
	}
	if err := roundTrip(ctx, a, b, 7000, "still here"); err != nil {
		t.Fatal(err)
	}

	// The relay is replaced by a new one: b sleeps at its next idle period.
	r.oldRelay.Store(false)
	eventually(t, "b to fall asleep with the new relay", func() bool { return asleep(b) })
}

// A member that is not on demand never polls and never sleeps.
func TestAlwaysOnNeverPolls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRelay(t, ctx)
	a := joinAndStart(t, ctx, r.invite(t, "a"))
	eventually(t, "a to connect", func() bool { return a.node.Status().Connected })
	time.Sleep(3 * testIdle)
	if st := a.node.Status(); !st.Connected || st.Asleep || st.Idle != 0 || r.polls.Load() != 0 {
		t.Fatalf("an always-on member: %+v, %d polls", st, r.polls.Load())
	}
}

// records keeps log messages, for counting warnings.
type records struct {
	mu   sync.Mutex
	msgs []string
}

func (r *records) Enabled(context.Context, slog.Level) bool { return true }
func (r *records) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r *records) WithGroup(string) slog.Handler            { return r }
func (r *records) Handle(_ context.Context, rec slog.Record) error {
	var b strings.Builder
	b.WriteString(rec.Message)
	rec.Attrs(func(a slog.Attr) bool { b.WriteString(" " + a.String()); return true })
	r.mu.Lock()
	r.msgs = append(r.msgs, b.String())
	r.mu.Unlock()
	return nil
}

func (r *records) count(sub string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, m := range r.msgs {
		if strings.Contains(m, sub) {
			n++
		}
	}
	return n
}
