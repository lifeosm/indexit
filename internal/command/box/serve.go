package box

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"go.octolab.org/toolset/indexit/internal/box"
)

// Expose exactly one member to a local player for the lifetime of this command.
// A fresh capability URL protects against ambient access from unrelated pages.
func serveCommand() *cobra.Command {
	var from string
	cmd := reading("serve BOX.it NAME", "Print a temporary seekable loopback URL for one audio or video file", cobra.ExactArgs(2), func(c *cobra.Command, a *box.Archive, args []string) error {
		name := args[0]
		source, err := a.Source(name, from)
		if err != nil {
			return err
		}
		if source != a {
			defer source.Close()
		}
		f, err := source.Lookup(name)
		if err != nil {
			return err
		}
		media := f.MediaType()
		if media == "" {
			return errors.New("expected a recognized audio or video format")
		}
		ctx := c.Context()
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		defer ln.Close()
		host, path := ln.Addr().String(), "/"+rand.Text()
		srv := &http.Server{Handler: mediaHandler(source, f, media, host, path), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
		if _, err = fmt.Fprintf(c.OutOrStdout(), "http://%s%s\n", host, path); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ln) }()
		defer srv.Close()
		select {
		case <-ctx.Done():
			return nil
		case err = <-done:
			return err
		}
	})
	cmd.Flags().StringVar(&from, "from", "", "matching full container for an omitted member")
	return cmd
}

func mediaHandler(a *box.Archive, f box.File, media, host, path string) http.Handler {
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		default:
			http.Error(w, "too many active streams", http.StatusServiceUnavailable)
			return
		}
		stream, err := a.Reader(r.Context(), f.Name)
		if err != nil {
			http.Error(w, "media unavailable", http.StatusGone)
			return
		}
		w.Header().Set("Content-Type", media)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("ETag", fmt.Sprintf("%q", f.SHA256))
		http.ServeContent(w, r, f.Name, time.Time{}, stream)
	})
}
