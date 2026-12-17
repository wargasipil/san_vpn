package main

import (
	"strings"
	"testing"

	"rsc.io/qr"
)

// parseQR reads a code renderQR drew back into modules: dark = true.
func parseQR(t *testing.T, out string) [][]bool {
	t.Helper()
	var grid [][]bool
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		var top, bottom []bool
		for _, r := range line {
			switch r {
			case '█':
				top, bottom = append(top, false), append(bottom, false)
			case '▀':
				top, bottom = append(top, false), append(bottom, true)
			case '▄':
				top, bottom = append(top, true), append(bottom, false)
			case ' ':
				top, bottom = append(top, true), append(bottom, true)
			default:
				t.Fatalf("unexpected %q in the code", r)
			}
		}
		grid = append(grid, top, bottom)
	}
	return grid
}

// The drawing holds exactly the encoder's modules, inside a light border.
func TestQRRendersTheCode(t *testing.T) {
	text := "sanvpn1_" + strings.Repeat("eyJ1cmwiOiJodHRwczovL3R1bm5lbC5leGFtcGxlIn0", 6)
	var b strings.Builder
	if err := writeQR(&b, text); err != nil {
		t.Fatal(err)
	}
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		t.Fatal(err)
	}
	grid := parseQR(t, b.String())
	side := code.Size + 2*qrQuiet
	if len(grid[0]) != side || len(grid) < side || len(grid) > side+1 {
		t.Fatalf("drawing is %dx%d, want %dx%d", len(grid[0]), len(grid), side, side)
	}
	for y := range grid {
		for x := range grid[y] {
			cx, cy := x-qrQuiet, y-qrQuiet
			want := cx >= 0 && cy >= 0 && cx < code.Size && cy < code.Size && code.Black(cx, cy)
			if grid[y][x] != want {
				t.Fatalf("module (%d,%d) dark=%v, want %v", cx, cy, grid[y][x], want)
			}
		}
	}
	if side > 80 {
		t.Fatalf("a typical invite's code is %d columns wide; it must fit an 80-column terminal", side)
	}
}

// --qr prints the code; output that is not a terminal (a file, a pipe, this
// test's buffer) gets only the text unless asked.
func TestRelayInviteQR(t *testing.T) {
	dir := t.TempDir()
	mustRun(t, "--state", dir, "relay", "init", "--url", "https://tunnel.example")
	out := mustRun(t, "--state", dir, "relay", "invite", "phone")
	if strings.Contains(out, "█") || strings.Contains(out, "scan this") {
		t.Fatalf("invite into a buffer drew a QR code:\n%s", out)
	}
	out = mustRun(t, "--state", dir, "relay", "invite", "--qr", "phone2")
	if !strings.Contains(out, "scan this with the San VPN app") || !strings.Contains(out, "█") {
		t.Fatalf("--qr drew no code:\n%s", out)
	}
	if inviteURL(t, out) != "https://tunnel.example" {
		t.Fatalf("--qr lost the invite text:\n%s", out)
	}
	// The drawing encodes the very invite printed above it.
	blob := inviteRE.FindString(out)
	start := strings.Index(out, "█")
	start = strings.LastIndex(out[:start], "\n") + 1
	end := strings.Index(out[start:], "\n\n")
	var want strings.Builder
	if err := writeQR(&want, blob); err != nil {
		t.Fatal(err)
	}
	if got := out[start:start+end] + "\n"; got != want.String() {
		t.Fatalf("the code drawn is not the invite's")
	}
}
