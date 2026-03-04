package telegram

import (
	"context"
	"fmt"
	"io"

	"github.com/gotd/td/telegram/auth/qrlogin"

	"go.octolab.org/toolset/indexit/internal/command/internal/terminalqr"
)

// showQR returns a tgsvc.ShowQR that prints scanning instructions and renders
// the login token as a scannable QR code to w. It may be invoked repeatedly as
// the token is re-issued on expiry.
func showQR(w io.Writer) func(context.Context, qrlogin.Token) error {
	return func(_ context.Context, token qrlogin.Token) error {
		if _, err := fmt.Fprintln(w,
			"\nScan to log in — Telegram on your phone: Settings → Devices → Link Desktop Device"); err != nil {
			return err
		}
		if err := renderQR(w, token.URL()); err != nil {
			return err
		}
		_, err := fmt.Fprintf(w, "waiting for confirmation… (QR valid until %s, will refresh automatically)\n",
			token.Expires().Format("15:04:05"))
		return err
	}
}

func renderQR(w io.Writer, text string) error {
	return terminalqr.Render(w, text, 2)
}
