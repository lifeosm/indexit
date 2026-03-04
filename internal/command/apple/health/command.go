// Package health receives, browses and exports Apple Health samples from Octopus.
package health

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"go.octolab.org/toolset/indexit/internal/command/selection"
	"go.octolab.org/toolset/indexit/internal/exitcode"
)

func New() *cobra.Command {
	c := &cobra.Command{Use: "health", Short: "Sync and browse Apple Health data from Octopus"}
	c.AddCommand(command("metrics", "List metric types, sources, units, counts and days"),
		command("tree", "Show families and metric types"), command("list", "Stream samples for fx or fzf"),
		command("show", "Read one sample by ID"), command("export", "Write samples to stdout or one file per metric"))
	pairs, revoke := pairingCommands()
	c.AddCommand(receive(), pairs, revoke)
	return c
}

func TUI() *cobra.Command {
	return command("health", "Browse Health samples and select metrics or individual samples")
}

func usage(s string) error { return exitcode.New(exitcode.Usage, errors.New(s)) }

func command(name, short string) *cobra.Command {
	c := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs}
	var f filters
	var o output
	var demo, ids, synced bool
	var depth int
	p := c.Flags()
	p.BoolVar(&demo, "demo", false, "use fictional Health samples")
	p.BoolVar(&synced, "synced", false, "read samples synced from Octopus (default)")
	c.MarkFlagsMutuallyExclusive("demo", "synced")
	if name != "show" {
		p.StringVar(&f.metric, "metric", "", "metric name (e.g. HeartRate) or full type identifier")
		p.StringVar(&f.family, "family", "", strings.Join(families, ", "))
		p.StringVar(&f.query, "query", "", "case-insensitive substring of the type identifier")
		p.StringVar(&f.unit, "unit", "", "exact original unit")
		p.StringVar(&f.origin, "origin", "", "exact source from the received sample")
		p.StringVar(&f.from, "from", "", "first start day YYYY-MM-DD as recorded, inclusive")
		p.StringVar(&f.to, "to", "", "last start day YYYY-MM-DD as recorded, inclusive")
		p.IntVar(&f.limit, "limit", 0, "first N matching samples in source order, before grouping (0 for all)")
	}
	if name == "show" || name == "list" || name == "export" {
		p.StringVar(&f.id, "id", "", "one sample ID from list output")
	}
	formats := []string{"jsonl", "tsv"}
	switch name {
	case "tree":
		formats = []string{"text", "jsonl"}
		p.BoolVar(&ids, "ids", false, "include full identifiers in text")
		p.IntVarP(&depth, "level", "L", 0, "maximum depth: 1 families, 2 metrics (0 for all)")
	case "show", "export", "health":
		formats = []string{"jsonl", "markdown", "tsv", "text"}
		if name == "show" {
			formats = []string{"text", "jsonl", "markdown", "tsv"}
		} else {
			p.StringVarP(&o.dir, "output", "o", "", "write new files to a directory (default format: markdown)")
		}
		p.BoolVar(&o.front, "frontmatter", true, "include YAML at the start of Markdown")
	}
	p.StringVarP(&o.format, "format", "f", formats[0], fmt.Sprintf("output format %v", formats))
	c.RunE = func(c *cobra.Command, _ []string) error {
		if err := selection.Validate(c); err != nil {
			return err
		}
		if name == "show" && f.id == "" {
			return usage("show requires --id")
		}
		if f.family != "" && !slices.Contains(families, f.family) {
			return usage("unknown --family, use " + strings.Join(families, ", "))
		}
		if !slices.Contains(formats, o.format) || depth < 0 || depth > 2 || f.limit < 0 {
			return usage("check --format, --level (0–2) and non-negative --limit")
		}
		if o.dir != "" && !p.Changed("format") {
			o.format = "markdown"
		}
		for _, day := range []string{f.from, f.to} {
			if day != "" {
				if _, err := time.Parse(time.DateOnly, day); err != nil {
					return usage("use YYYY-MM-DD for start dates")
				}
			}
		}
		if f.to != "" && f.from > f.to {
			return usage("--from must not follow --to")
		}
		f.query = strings.ToLower(f.query)
		if name == "health" && (!term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd()))) {
			return errors.New("TUI needs a terminal on stdin and stderr")
		}
		ctx, w := c.Context(), c.OutOrStdout()
		scan := sampleScan(scanDemo)
		if !demo {
			store, err := healthStore()
			if err != nil {
				return err
			}
			scan = func(ctx context.Context, f filters, visit func(sample) error) error {
				return scanSynced(ctx, store, f, visit)
			}
		}
		o.demo = demo
		switch name {
		case "tree", "metrics":
			cat := catalog{}
			if err := scan(ctx, f, func(s sample) error { _, e := cat.add(s); return e }); err != nil {
				return err
			}
			return cat.write(w, o.format, name == "tree", ids, depth)
		case "health":
			return browse(c, scan, f, demo, o)
		default:
			return o.export(ctx, scan, w, f, nil)
		}
	}
	return c
}
