//go:build !windows

package state

import (
	"os"
	"testing"
)

// The service's folder (/etc/san_vpn/<profile>) is root's alone: 0700, also
// when it existed before with looser permissions.
func TestRestrictMode(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDir(dir, true); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v, want 0700", fi.Mode().Perm())
	}
}
