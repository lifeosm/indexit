// Package box exposes local container operations and a terminal browser.
package box

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"go.octolab.org/toolset/indexit/internal/box"
	"go.octolab.org/toolset/indexit/internal/exitcode"
	"go.octolab.org/toolset/indexit/internal/terminal"
)

func reading(use, short string, args cobra.PositionalArgs, run func(*cobra.Command, *box.Archive, []string) error) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: short, Args: args}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		a, err := box.Open(args[0])
		if err != nil {
			return err
		}
		defer a.Close()
		return run(c, a, args[1:])
	}
	return cmd
}

func New() *cobra.Command {
	root := &cobra.Command{Use: "box", Short: "Edit .it containers and reconcile media projections"}
	var entry, format string
	var light, present bool
	var omit []string
	pack := &cobra.Command{
		Use:   "pack OUTPUT.it FILE...",
		Short: "Create a SQLite container with a new UID and SHA-256 inventory",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			return box.Pack(c.Context(), args[0], entry, args[1:])
		},
	}
	pack.Flags().StringVar(&entry, "entry", "index.md", "default member name")

	cp := reading("copy INPUT.it OUTPUT.it", "Make a working projection of a full container", cobra.ExactArgs(2), func(c *cobra.Command, a *box.Archive, args []string) error {
		return a.Copy(c.Context(), args[0], light, omit)
	})
	cp.Flags().BoolVar(&light, "light", false, "omit known audio and video extensions except the entry")
	cp.Flags().StringArrayVar(&omit, "omit", nil, "skip a member by exact name (repeatable)")

	list := reading("list BOX.it", "List the inventory, including omitted files", cobra.ExactArgs(1), func(c *cobra.Command, a *box.Archive, _ []string) error {
		return inventory(c.OutOrStdout(), a.Manifest, format, present)
	})
	list.Flags().StringVarP(&format, "format", "f", "jsonl", "output format [jsonl tsv]")
	list.Flags().BoolVar(&present, "present", false, "list resident files only")

	var offset, length int64
	cat := reading("cat BOX.it [NAME]", "Stream a member or the entry to stdout", cobra.RangeArgs(1, 2), func(c *cobra.Command, a *box.Archive, args []string) error {
		name := a.Entry
		if len(args) > 0 {
			name = args[0]
		}
		if offset == 0 && length == -1 {
			return emit(c.Context(), c.OutOrStdout(), a, name)
		}
		if out, ok := c.OutOrStdout().(*os.File); ok && term.IsTerminal(int(out.Fd())) {
			return errors.New("redirect range output to a file or pipe")
		}
		r, err := a.Reader(c.Context(), name)
		if err != nil {
			return err
		}
		if offset < 0 || offset > r.Size() || length < -1 || length > r.Size()-offset {
			return errors.New("invalid byte range")
		}
		n := length
		if n == -1 {
			n = r.Size() - offset
		}
		_, err = io.CopyN(c.OutOrStdout(), io.NewSectionReader(r, offset, n), n)
		return err
	})

	cat.Flags().Int64Var(&offset, "offset", 0, "start at this byte (zero-based)")
	cat.Flags().Int64Var(&length, "length", -1, "exact number of bytes, -1 to end")
	show := reading("show BOX.it", "Print the complete manifest as JSON", cobra.ExactArgs(1), func(c *cobra.Command, a *box.Archive, _ []string) error {
		return json.NewEncoder(c.OutOrStdout()).Encode(a.Manifest)
	})

	diff := reading("diff LEFT.it RIGHT.it", "Compare UIDs, entries and inventories as JSON without hashing payloads", cobra.ExactArgs(2), func(c *cobra.Command, a *box.Archive, args []string) error {
		b, err := box.Open(args[0])
		if err != nil {
			return err
		}
		defer b.Close()
		return json.NewEncoder(c.OutOrStdout()).Encode(box.Diff(a.Manifest, b.Manifest))
	})

	verify := reading("verify BOX.it", "Check resident SHA-256 digests and report omissions", cobra.ExactArgs(1), func(c *cobra.Command, a *box.Archive, _ []string) error {
		if err := a.Verify(c.Context()); err != nil {
			return err
		}
		n := count(a.Files)
		return json.NewEncoder(c.OutOrStdout()).Encode(map[string]any{"uid": a.UID, "verified": n, "omitted": len(a.Files) - n})
	})
	root.AddCommand(pack, cp, list, cat, show, diff, verify, putCommand(), syncCommand(), serveCommand(), extractCommand())
	addEdits(root)
	return root
}

func count(files []box.File) int {
	n := 0
	for _, f := range files {
		if f.Present {
			n++
		}
	}
	return n
}

func inventory(out io.Writer, m box.Manifest, format string, present bool) error {
	enc := json.NewEncoder(out)
	for _, f := range m.Files {
		if present && !f.Present {
			continue
		}
		var err error
		switch format {
		case "jsonl":
			err = enc.Encode(struct {
				UID   string `json:"uid"`
				Entry bool   `json:"entry"`
				box.File
			}{m.UID, f.Name == m.Entry, f})
		case "tsv":
			_, err = fmt.Fprintf(out, "%s\t%t\t%d\t%s\t%s\t%t\n", f.Name, f.Present, f.Size, f.SHA256, m.UID, f.Name == m.Entry)
		default:
			return exitcode.New(exitcode.Usage, errors.New("expected jsonl or tsv"))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Keep raw bytes intact in pipes. Never send arbitrary control sequences
// or an unbounded blob to a user's terminal.
func emit(ctx context.Context, w io.Writer, a *box.Archive, name string) error {
	out, ok := w.(*os.File)
	if !ok || !term.IsTerminal(int(out.Fd())) {
		return a.Write(ctx, name, w)
	}
	f, err := a.Lookup(name)
	if err != nil {
		return err
	}
	const limit = 2 << 20
	if !f.Text() || f.Size > limit {
		return errors.New("redirect binary or large output to a file or pipe")
	}
	data, err := a.Preview(name, limit)
	if err != nil {
		return err
	}
	if !displayable(data) {
		return errors.New("redirect binary or non-UTF-8 output to a file or pipe")
	}
	_, err = io.WriteString(w, terminal.Safe(w, string(data)))
	return err
}

func displayable(data []byte) bool {
	return bytes.IndexByte(data, 0) < 0 && utf8.Valid(data)
}
