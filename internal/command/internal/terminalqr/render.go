// Package terminalqr renders scannable QR codes with Unicode half blocks.
package terminalqr

import (
	"fmt"
	"io"
	"strings"

	"rsc.io/qr"
)

// Render draws dark QR modules on a forced white background.
func Render(w io.Writer, text string, border int) error {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return fmt.Errorf("encode qr: %w", err)
	}

	black := func(x, y int) bool {
		if x < 0 || y < 0 || x >= code.Size || y >= code.Size {
			return false
		}
		return code.Black(x, y)
	}

	var b strings.Builder
	for y := -border; y < code.Size+border; y += 2 {
		b.WriteString("\x1b[107m\x1b[30m") // bright-white background, black foreground
		for x := -border; x < code.Size+border; x++ {
			top, bottom := black(x, y), black(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█") // full block
			case top:
				b.WriteString("▀") // upper half block
			case bottom:
				b.WriteString("▄") // lower half block
			default:
				b.WriteByte(' ')
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	_, err = io.WriteString(w, b.String())
	return err
}
