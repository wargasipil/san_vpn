package relay_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/wargasipil/san_vpn/internal/relay"
	"github.com/wargasipil/san_vpn/internal/state"
	"github.com/wargasipil/san_vpn/internal/wire"
)

// members is a relay with one member per name, and their private keys.
func members(t *testing.T, names ...string) (*relay.Server, string, map[string]wire.Key) {
	t.Helper()
	ctx := context.Background()
	store := state.File(filepath.Join(t.TempDir(), state.RelayFile))
	keys := map[string]wire.Key{}
	var st relay.State
	if err := store.Update(ctx, &st, func() error {
		if err := st.Init(relay.DefaultNetwork); err != nil {
			return err
		}
		ip := st.Network.Addr()
		for _, name := range names {
			key, err := wire.GenerateKey()
			if err != nil {
				return err
			}
			keys[name] = key
			ip = ip.Next()
			st.Nodes = append(st.Nodes, relay.Node{Name: name, PublicKey: key.Public(), IP: ip})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	srv, err := relay.New(ctx, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts.URL, keys
}

// pollReply is one poll's answer, as raw as it came.
type pollReply struct {
	status int
	keys   []string // the JSON object's keys, sorted
	resp   wire.PollResponse
}

// pollWith posts a poll as key, at time at, signed with mac (nil: the right
// MAC for key and the relay).
func pollWith(t *testing.T, url string, srv *relay.Server, key wire.Key, at time.Time, mac []byte) pollReply {
	t.Helper()
	pub := key.Public()
	ms := at.UnixMilli()
	if mac == nil {
		shared, err := key.Shared(srv.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		mac = wire.PollMAC(shared, wire.RoleNode, pub, ms, false)
	}
	body, _ := json.Marshal(wire.PollRequest{PublicKey: pub, Time: ms, EveryMs: 15000, MAC: mac})
	res, err := http.Post(url+wire.PollPath, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	r := pollReply{status: res.StatusCode}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("poll answered %s: %s", res.Status, raw)
	}
	for k := range obj {
		r.keys = append(r.keys, k)
	}
	if len(r.keys) == 2 && r.keys[0] > r.keys[1] {
		r.keys[0], r.keys[1] = r.keys[1], r.keys[0]
	}
	_ = json.Unmarshal(raw, &r.resp)
	return r
}

// proven reports whether a poll answer carries the relay's proof for key.
func proven(t *testing.T, srv *relay.Server, key wire.Key, at time.Time, r pollReply) bool {
	t.Helper()
	shared, _ := key.Shared(srv.PublicKey())
	return hmac.Equal(r.resp.Proof, wire.PollMAC(shared, wire.RoleRelay, key.Public(), at.UnixMilli(), r.resp.Wanted))
}

// A poll proves the member to the relay and the answer to the member; a
// stranger, a bad MAC and a stale time all get an answer shaped exactly like
// a member's "not wanted", whose proof only fails for the member itself.
func TestPollAuth(t *testing.T) {
	srv, url, keys := members(t, "a", "b")
	now := time.Now()

	good := pollWith(t, url, srv, keys["b"], now, nil)
	if good.status != http.StatusOK || good.resp.Wanted || !proven(t, srv, keys["b"], now, good) {
		t.Fatalf("a member's poll: %+v", good)
	}

	// Make b wanted first, so a refusal that leaked the flag would show.
	a, _ := connect(t, context.Background(), url, srv, keys["a"], 0)
	if err := a.Write(context.Background(), websocket.MessageBinary, wire.Frame(keys["b"].Public(), []byte("handshake"))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "b to be wanted", func() bool { return pollWith(t, url, srv, keys["b"], time.Now(), nil).resp.Wanted })

	stranger, _ := wire.GenerateKey()
	badMAC := make([]byte, 32)
	for name, r := range map[string]pollReply{
		"a bad MAC":         pollWith(t, url, srv, keys["b"], now, badMAC),
		"another key's MAC": pollWith(t, url, srv, keys["b"], now, pollWith(t, url, srv, keys["a"], now, nil).resp.Proof),
		"an unknown key":    pollWith(t, url, srv, stranger, now, nil),
		"a stale time":      pollWith(t, url, srv, keys["b"], now.Add(-wire.PollWindow-time.Minute), nil),
		"a future time":     pollWith(t, url, srv, keys["b"], now.Add(wire.PollWindow+time.Minute), nil),
	} {
		if r.status != good.status || len(r.keys) != len(good.keys) || r.keys[0] != good.keys[0] || r.keys[1] != good.keys[1] {
			t.Errorf("%s: answered %d %v, a member gets %d %v", name, r.status, r.keys, good.status, good.keys)
		}
		if r.resp.Wanted || len(r.resp.Proof) != len(good.resp.Proof) {
			t.Errorf("%s: %+v", name, r.resp)
		}
	}
	if r := pollWith(t, url, srv, keys["b"], now, badMAC); proven(t, srv, keys["b"], now, r) {
		t.Error("a refused poll carried a valid proof")
	}
}

// A packet for a member with no connection marks it wanted; its connecting
// clears the mark, and an unused mark runs out.
func TestPollWanted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv, url, keys := members(t, "a", "b", "c")
	var mu sync.Mutex
	clock := time.Now()
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	srv.SetClock(now)
	wanted := func(name string) bool {
		r := pollWith(t, url, srv, keys[name], now(), nil)
		if !proven(t, srv, keys[name], now(), r) {
			t.Fatalf("%s's poll was refused", name)
		}
		return r.resp.Wanted
	}

	a, _ := connect(t, ctx, url, srv, keys["a"], 0)
	if wanted("b") {
		t.Fatal("b wanted before anyone sent it anything")
	}
	stranger, _ := wire.GenerateKey()
	for _, to := range []wire.Key{keys["b"].Public(), stranger.Public()} {
		if err := a.Write(ctx, websocket.MessageBinary, wire.Frame(to, []byte("handshake"))); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "b to be wanted", func() bool { return wanted("b") })
	if wanted("c") {
		t.Fatal("c is wanted, though nothing was sent to it")
	}

	// b connects: the mark is spent. Once it leaves again, it is not
	// wanted until someone sends to it again.
	b, _ := connect(t, ctx, url, srv, keys["b"], 0)
	if wanted("b") {
		t.Fatal("b is wanted while connected")
	}
	until(t, ctx, a, "b", func(p wire.Peer) bool { return p.Online })
	_ = b.CloseNow()
	until(t, ctx, a, "b", func(p wire.Peer) bool { return !p.Online })
	if wanted("b") {
		t.Fatal("b is still wanted after it connected")
	}

	// A mark nobody polls for runs out.
	if err := a.Write(ctx, websocket.MessageBinary, wire.Frame(keys["c"].Public(), []byte("handshake"))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "c to be wanted", func() bool { return wanted("c") })
	mu.Lock()
	clock = clock.Add(3 * time.Minute)
	mu.Unlock()
	srv.Sweep()
	if r := pollWith(t, url, srv, keys["c"], now(), nil); r.resp.Wanted {
		t.Fatal("c is still wanted three minutes on")
	}
}

// A member that polls shows as asleep to the others, not offline, and as
// offline again once it stops polling.
func TestPollShowsAsleep(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv, url, keys := members(t, "a", "b")
	var mu sync.Mutex
	clock := time.Now()
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	srv.SetClock(now)

	a, _ := connect(t, ctx, url, srv, keys["a"], 0)
	if p := peerIn(t, ctx, a, "b"); p.Online || p.Asleep {
		t.Fatalf("b before it polled: %+v", p)
	}
	pollWith(t, url, srv, keys["b"], now(), nil)
	if p := peerIn(t, ctx, a, "b"); p.Online || !p.Asleep {
		t.Fatalf("b after it polled: %+v", p)
	}

	mu.Lock()
	clock = clock.Add(2 * time.Minute) // past three polls of 15s, and the 45s floor
	mu.Unlock()
	if !srv.Sweep() {
		t.Fatal("the sweep did not notice b stopped polling")
	}
	srv.Reload(ctx) // what Watch does after a sweep that found someone gone: a broadcast
	if p := peerIn(t, ctx, a, "b"); p.Online || p.Asleep {
		t.Fatalf("b after it stopped polling: %+v", p)
	}
}

// peerIn reads member lists on c until the next one, and returns name in it.
func peerIn(t *testing.T, ctx context.Context, c *websocket.Conn, name string) wire.Peer {
	t.Helper()
	for {
		m, err := wire.ReadMessage(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if m.Type != wire.TypeNetmap {
			continue
		}
		for _, p := range m.Netmap.Peers {
			if p.Name == name {
				return p
			}
		}
		t.Fatalf("%s not in the member list", name)
	}
}

// until reads member lists on c until one shows name as cond wants it.
func until(t *testing.T, ctx context.Context, c *websocket.Conn, name string, cond func(wire.Peer) bool) {
	t.Helper()
	for !cond(peerIn(t, ctx, c, name)) {
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A member that closed its connection to sleep and wakes names the id it
// had, and keeps it, so peers do not take the wake for a restart. Another
// id, or a member that connects fresh, gets a new one.
func TestWakeKeepsTheConnectionID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv, url, keys := members(t, "a", "b")

	first, _ := connect(t, ctx, url, srv, keys["b"], 0)
	id := selfConn(t, ctx, first)
	_ = first.CloseNow()
	a, _ := connect(t, ctx, url, srv, keys["a"], 0)
	until(t, ctx, a, "b", func(p wire.Peer) bool { return !p.Online })

	woken, _ := connect(t, ctx, url, srv, keys["b"], id)
	if got := selfConn(t, ctx, woken); got != id {
		t.Fatalf("woken member got id %d, want %d", got, id)
	}
	_ = woken.CloseNow()
	until(t, ctx, a, "b", func(p wire.Peer) bool { return !p.Online })

	other, _ := connect(t, ctx, url, srv, keys["b"], id+2)
	if got := selfConn(t, ctx, other); got == id || got == 0 {
		t.Fatalf("a wrong id was honoured: got %d", got)
	}
}
