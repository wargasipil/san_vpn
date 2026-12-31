package member

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wargasipil/san_vpn/internal/node"
	"github.com/wargasipil/san_vpn/internal/state"
)

// joined makes profile name of dir a membership (a node.json), with a
// status file written at updated when updated is not zero.
func joined(t *testing.T, dir, name string, updated time.Time) {
	t.Helper()
	pdir := state.ProfileDir(dir, name)
	if err := os.MkdirAll(pdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, state.NodeFile), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !updated.IsZero() {
		if err := state.Save(filepath.Join(pdir, state.StatusFile), node.Status{Updated: updated, PID: 42, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStatus(t *testing.T) {
	dir := t.TempDir()
	if _, ok := Status(dir); ok {
		t.Fatal("no status file: want not running")
	}

	joined(t, dir, state.DefaultProfile, time.Now())
	st, ok := Status(dir)
	if !ok || st.PID != 42 {
		t.Fatalf("fresh status: got ok=%v pid=%d, want running pid 42", ok, st.PID)
	}

	joined(t, dir, state.DefaultProfile, time.Now().Add(-StaleAfter-time.Second))
	if st, ok := Status(dir); ok {
		t.Fatalf("status older than StaleAfter: want not running, got %+v", st)
	}
}

func TestRunning(t *testing.T) {
	dir := t.TempDir()
	if name, _, ok := Running(dir); ok {
		t.Fatalf("no profiles: want none running, got %q", name)
	}

	joined(t, dir, state.DefaultProfile, time.Now().Add(-time.Minute)) // a crashed up
	joined(t, dir, "cloudrun", time.Now())
	joined(t, dir, "office", time.Time{}) // joined, never up
	name, st, ok := Running(dir)
	if !ok || name != "cloudrun" || st.Name != "cloudrun" {
		t.Fatalf("got %q ok=%v (status of %q), want cloudrun", name, ok, st.Name)
	}
}
