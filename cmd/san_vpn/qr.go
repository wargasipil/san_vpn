package main

import (
	"io"
	"os"
	"strings"

	"rsc.io/qr"
)

// qrQuiet is the light border around the code, in modules. The standard
// asks for four; two is what phone scanners need, and keeps the code inside
// an 80-column terminal.
const qrQuiet = 2

// writeQR prints text as a QR code made of half-block characters, two rows
// of modules per line of text. Light modules are drawn as blocks and dark
// ones left blank, so on the usual dark terminal it shows dark-on-light, as
// a phone's scanner expects.
func writeQR(w io.Writer, text string) error {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return err
	}
	return renderQR(w, code.Size, code.Black)
}

// renderQR draws a size x size grid whose dark modules black reports.
func renderQR(w io.Writer, size int, black func(x, y int) bool) error {
	light := func(x, y int) bool {
		if x < 0 || y < 0 || x >= size || y >= size {
			return true // the quiet zone
		}
		return !black(x, y)
	}
	var b strings.Builder
	for y := -qrQuiet; y < size+qrQuiet; y += 2 {
		for x := -qrQuiet; x < size+qrQuiet; x++ {
			top, bottom := light(x, y), light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// isTerminal says whether w is a terminal (a console on Windows), where a
// QR code can be scanned off the screen, rather than a file or a pipe.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
