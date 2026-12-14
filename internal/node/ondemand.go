package node

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/wargasipil/san_vpn/internal/wire"
)

// On demand: a node that may close its relay connection when nothing uses it.
//
// Every member normally holds one WebSocket to the relay all the time. On
// Cloud Run with request-based billing an open request is billed for as long
// as it is open, so a network nobody uses still costs a full instance. An
// on-demand node closes the connection after Options.Idle with no WireGuard
// packet either way, and then:
//
//   - wakes when it has a packet to send: the bind queues the packet and
//     the node connects;
//   - asks the relay every Options.Poll whether anyone wants it, with a short
//     plain request (wire.PollRequest). A peer's packet for a member without
//     a connection is dropped at the relay, which remembers the member as
//     wanted; the next poll says so, and the member connects. The peer's
//     WireGuard resends its handshake every five seconds, and the next one
//     goes through.
//
// WireGuard keeps every peer configured while the node sleeps, so a peer can
// still send to a sleeping member: that send is what marks it wanted.

const (
	// pollTimeout bounds one poll. It is long because the first request to
	// a Cloud Run service that scaled to zero waits for an instance to
	// start, which can take several seconds.
	pollTimeout = 30 * time.Second
	// pollBackoffMax caps the wait between polls while the relay cannot be
	// reached. A relay nobody can reach cannot pass on a packet either.
	pollBackoffMax = 2 * time.Minute
)

// errIdle ends a session the idle watch closed so the node can sleep.
var errIdle = errors.New("idle")

var (
	// errPollUnsupported is a relay older than on demand: it has no poll
	// endpoint, so nothing could wake a sleeping node, and the node stays
	// connected instead.
	errPollUnsupported = errors.New("the relay does not answer polls; it is older than on-demand connections, so this machine stays connected (deploy the new relay to let it sleep)")
	// errPollRefused is a poll the relay did not recognise: its answer
	// carries no proof made with this node's key.
	errPollRefused = errors.New("the relay did not recognise this machine's poll (is the clock more than two minutes off, or was it removed?); this machine stays connected")
)

// watchIdle waits until the node has seen no WireGuard traffic for
// Options.Idle and reports true, or false when ctx ends first. Before it
// reports true it asks the relay one poll: a relay that cannot answer polls
// could never wake the node, so then the node stays connected, says why once,
// and asks again after another idle period.
func (n *Node) watchIdle(ctx context.Context) bool {
	check := min(max(n.o.Idle/4, 10*time.Millisecond), 5*time.Second)
	t := time.NewTicker(check)
	defer t.Stop()
	var notBefore time.Time
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
		if time.Since(n.bind.lastActivity()) < n.o.Idle || time.Now().Before(notBefore) {
			continue
		}
		_, err := n.poll(ctx)
		switch {
		case err == nil:
			n.warned.Store(nil)
			return true
		case ctx.Err() != nil:
			return false
		}
		n.warnPoll(err)
		notBefore = time.Now().Add(n.o.Idle)
	}
}

// sleep waits, with the relay connection closed, until the node has a packet
// to send or the relay says it is wanted, and reports true; false when ctx
// ends. A relay that turns out not to answer polls wakes it too: staying
// connected is safer than staying unreachable.
func (n *Node) sleep(ctx context.Context) bool {
	n.bind.sleep()
	n.setAsleep(true)
	defer n.setAsleep(false)

	wait := n.o.Poll
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-n.bind.wake:
			n.log.Info("waking: traffic to send")
			return true
		case <-t.C:
		}
		wanted, err := n.poll(ctx)
		switch {
		case ctx.Err() != nil:
			return false
		case err == nil && wanted:
			n.log.Info("waking: another member wants this machine")
			return true
		case err == nil:
			wait = n.o.Poll
			n.warned.Store(nil)
			n.setError(nil)
		case errors.Is(err, errPollUnsupported), errors.Is(err, errPollRefused):
			n.warnPoll(err)
			return true
		default:
			// The relay cannot be reached, or is starting: back off.
			wait = min(wait*2, max(pollBackoffMax, n.o.Poll))
			n.setError(err)
			n.log.Debug("poll", "err", err, "next", wait)
		}
		t.Reset(jitter(wait) + wait/2) // within [wait, 1.5 wait)
	}
}

// poll asks the relay whether anyone wants this node.
func (n *Node) poll(ctx context.Context) (bool, error) {
	cfg := n.o.Config
	shared, err := cfg.PrivateKey.Shared(cfg.RelayKey)
	if err != nil {
		return false, err
	}
	pub := cfg.PrivateKey.Public()
	now := time.Now().UnixMilli()
	body, err := json.Marshal(wire.PollRequest{
		PublicKey: pub,
		Time:      now,
		EveryMs:   n.o.Poll.Milliseconds(),
		MAC:       wire.PollMAC(shared, wire.RoleNode, pub, now, false),
	})
	if err != nil {
		return false, err
	}
	pctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodPost, cfg.RelayURL+wire.PollPath, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	setHeaders(req.Header, cfg.Headers)
	resp, err := n.o.HTTPClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("poll %s: %w", cfg.RelayURL, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if err != nil {
		return false, fmt.Errorf("poll %s: %w", cfg.RelayURL, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusMethodNotAllowed:
		return false, errPollUnsupported
	case resp.StatusCode != http.StatusOK:
		// A front starting an instance (503), throttling (429): try later.
		return false, fmt.Errorf("poll %s: relay answered %s", cfg.RelayURL, resp.Status)
	}
	var pr wire.PollResponse
	if err := json.Unmarshal(raw, &pr); err != nil || pr.Proof == nil {
		return false, errPollUnsupported // not our relay talking: a front's page
	}
	if !hmac.Equal(pr.Proof, wire.PollMAC(shared, wire.RoleRelay, pub, now, pr.Wanted)) {
		return false, errPollRefused
	}
	return pr.Wanted, nil
}

// warnPoll logs a poll problem once, until it changes or goes away.
func (n *Node) warnPoll(err error) {
	msg := err.Error()
	if old := n.warned.Swap(&msg); old != nil && *old == msg {
		return
	}
	n.log.Warn("on demand", "err", msg)
}

func (n *Node) setAsleep(v bool) {
	n.mu.Lock()
	n.asleep = v
	if v {
		n.slept = time.Now()
	}
	n.mu.Unlock()
	n.changed()
}
