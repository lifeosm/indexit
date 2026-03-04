package health

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"go.octolab.org/toolset/indexit/internal/command/apple/health/internal/syncstore"
	"go.octolab.org/toolset/indexit/internal/command/internal/terminalqr"
)

func healthStore() (syncstore.Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return syncstore.Store(filepath.Join(dir, "indexit", "health", "sync.db")), nil
}

func receive() *cobra.Command {
	var address string
	var pair bool
	cmd := &cobra.Command{Use: "receive", Short: "Receive Octopus Health samples over local HTTPS", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&address, "listen", "", "explicit local IP and port, e.g. 192.168.1.20:17844")
	cmd.Flags().BoolVar(&pair, "pair", false, "display one pairing QR for five minutes")
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		addr, err := netip.ParseAddrPort(address)
		if err != nil || addr.Addr().Zone() != "" || (!addr.Addr().IsPrivate() && !addr.Addr().IsLoopback()) {
			return usage("pass --listen with a private or loopback IP and port")
		}
		if pair && !term.IsTerminal(int(os.Stderr.Fd())) {
			return usage("--pair requires an interactive terminal for the private QR")
		}
		store, err := healthStore()
		if err != nil {
			return err
		}
		cfg, fingerprint, err := store.TLS(addr.Addr())
		if err != nil {
			return err
		}
		listener, err := new(net.ListenConfig).Listen(c.Context(), "tcp", addr.String())
		if err != nil {
			return err
		}
		defer listener.Close()
		origin := "https://" + listener.Addr().String()
		w := c.ErrOrStderr()
		if _, err = fmt.Fprintf(w, "Health receiver listening on %s\n", origin); err != nil {
			return err
		}
		var secret string
		var expires time.Time
		if pair {
			secret = syncstore.Secret()
			expires = time.Now().Add(5 * time.Minute)
			invitation, err := json.Marshal(syncstore.Invitation{Version: syncstore.Version, URL: origin, Fingerprint: fingerprint, Invitation: secret})
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(w, "Scan with Octopus within five minutes."); err != nil {
				return err
			}
			if err := terminalqr.Render(w, string(invitation), 4); err != nil {
				return err
			}
		}
		server := receiverServer(syncstore.Handler(store, secret, expires))
		stop := context.AfterFunc(c.Context(), func() { _ = server.Close() })
		defer stop()
		err = server.Serve(tls.NewListener(listener, cfg))
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
	return cmd
}

func receiverServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192,
	}
}

func pairingCommands() (*cobra.Command, *cobra.Command) {
	pairs := &cobra.Command{Use: "pairs", Short: "List Health sync pairings", Args: cobra.NoArgs}
	pairs.RunE = func(c *cobra.Command, _ []string) error {
		store, err := healthStore()
		if err != nil {
			return err
		}
		return store.Pairs(func(stream string, active bool) error {
			_, err := fmt.Fprintf(c.OutOrStdout(), "%s\t%t\n", stream, active)
			return err
		})
	}
	revoke := &cobra.Command{Use: "revoke STREAM", Short: "Revoke a Health sync pairing", Args: cobra.ExactArgs(1)}
	revoke.RunE = func(_ *cobra.Command, args []string) error {
		store, err := healthStore()
		if err != nil {
			return err
		}
		return store.Revoke(args[0])
	}
	return pairs, revoke
}

func scanSynced(ctx context.Context, store syncstore.Store, f filters, visit func(sample) error) error {
	count := 0
	done := errors.New("selected samples read")
	err := store.Scan(func(stream string, c syncstore.Change) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		family, prefix := "quantity", "HKQuantityTypeIdentifier"
		metric := strings.ToUpper(c.Type[:1]) + c.Type[1:]
		value := string(c.Value)
		if c.Type == "sleepAnalysis" {
			family, prefix = "category", "HKCategoryTypeIdentifier"
			stage, e := strconv.Unquote(value)
			if e != nil {
				return e
			}
			value = stage
		}
		s := sample{ID: stream + "/" + c.ID, Family: family, Metric: metric, Type: prefix + metric,
			Start: c.Start, End: c.End, Origin: c.Source, Unit: c.Unit, Value: value}
		if c.Zone != "" {
			s.Extra = map[string]string{"time_zone": c.Zone}
		}
		if !f.match(s) {
			return nil
		}
		if err := visit(s); err != nil {
			return err
		}
		count++
		if count == f.limit || f.id != "" {
			return done
		}
		return nil
	})
	if errors.Is(err, done) {
		return nil
	}
	if err == nil && f.id != "" {
		return errors.New("no matching synced Health sample for --id")
	}
	return err
}
