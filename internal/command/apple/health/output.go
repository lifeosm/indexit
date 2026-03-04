package health

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.octolab.org/toolset/indexit/internal/export"
	"go.octolab.org/toolset/indexit/internal/terminal"
)

type output struct {
	synced      bool
	format, dir string
	front       bool
}

func (cat catalog) write(w io.Writer, format string, tree, ids bool, depth int) error {
	rows := cat.sorted()
	enc := json.NewEncoder(w)
	if !tree {
		for _, m := range rows {
			var err error
			if format == "jsonl" {
				err = enc.Encode(m)
			} else {
				_, err = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\n", terminal.Clean(m.Type), terminal.Clean(m.Name), m.Family, m.Count, m.From, m.To, terminal.Clean(strings.Join(m.Units, ", ")), terminal.Clean(strings.Join(m.Origins, ", ")))
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	if format == "text" {
		if _, err := fmt.Fprintln(w, "Apple Health"); err != nil {
			return err
		}
	}
	for len(rows) > 0 {
		family := rows[0].Family
		n, count := 0, 0
		for n < len(rows) && rows[n].Family == family {
			count += rows[n].Count
			n++
		}
		branch, pad := "├── ", "│   "
		if n == len(rows) {
			branch, pad = "└── ", "    "
		}
		var err error
		if format == "text" {
			_, err = fmt.Fprintf(w, "%s%s · %d\n", branch, family, count)
		} else {
			err = enc.Encode(map[string]any{"family": family, "count": count, "metrics": n})
		}
		if err != nil {
			return err
		}
		if depth != 1 {
			for i, m := range rows[:n] {
				if format == "jsonl" {
					err = enc.Encode(m)
				} else {
					label := terminal.Clean(m.Name)
					if ids {
						label += " [" + terminal.Clean(m.Type) + "]"
					}
					twig := "├── "
					if i == n-1 {
						twig = "└── "
					}
					suffix := ""
					if len(m.Units) > 0 {
						suffix = "  " + terminal.Clean(strings.Join(m.Units, ", "))
					}
					_, err = fmt.Fprintf(w, "%s%s%s · %d%s\n", pad, twig, label, m.Count, suffix)
				}
				if err != nil {
					return err
				}
			}
		}
		rows = rows[n:]
	}
	return nil
}

func (s sample) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s  ·  %s\n%s  ·  %s\n%s", s.ID, s.Metric, s.reading(), s.Family, s.Type, s.Start)
	if s.End != "" {
		b.WriteString(" → " + s.End)
	}
	b.WriteString("\n")
	for _, v := range []struct{ label, value string }{{"Source", s.Origin}, {"Version", s.Version}, {"Created", s.Created}, {"Device", s.Device}} {
		if v.value != "" {
			fmt.Fprintf(&b, "%s  %s\n", v.label, terminal.Clean(v.value))
		}
	}
	if len(s.Extra) > 0 {
		a, _ := json.MarshalIndent(s.Extra, "", "  ")
		fmt.Fprintf(&b, "Attributes\n%s\n", a)
	}
	if len(s.Details) > 0 {
		a, _ := json.MarshalIndent(s.Details, "", "  ")
		fmt.Fprintf(&b, "Details\n%s\n", a)
	}
	return b.String()
}

func (o output) header(w io.Writer, s sample, oneType, oneRow bool) error {
	if o.format != "markdown" {
		return nil
	}
	title := "Apple Health"
	if oneType {
		title += " · " + terminal.Clean(s.Metric)
	}
	if o.front {
		extra := ""
		if oneType {
			extra = "type: " + export.YAMLQuote(s.Type) + "\nmetric: " + export.YAMLQuote(s.Metric) + "\nfamily: " + export.YAMLQuote(s.Family) + "\n"
			if oneRow {
				extra += "id: " + export.YAMLQuote(s.ID) + "\nstart: " + export.YAMLQuote(s.Start) + "\n"
			}
		}
		source, order := "Apple Health", "xml"
		if o.synced {
			source, order = "Octopus", "stream-and-sample"
		}
		if _, err := fmt.Fprintf(w, "---\nsource: %s\n%sorder: %s\n---\n\n", export.YAMLQuote(source), extra, export.YAMLQuote(order)); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "# %s\n\n| ID | Metric | Start | End | Reading | Source | Type | Details |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n", cell(title))
	return err
}

var escape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "&#124;", "\\", "&#92;", "[", "&#91;", "]", "&#93;", "!", "&#33;", "`", "&#96;", "*", "&#42;", "_", "&#95;")

func cell(v string) string { return escape.Replace(terminal.Clean(v)) }

func (o output) row(w io.Writer, s sample) error {
	var err error
	switch o.format {
	case "jsonl":
		err = json.NewEncoder(w).Encode(s)
	case "tsv":
		_, err = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, terminal.Clean(s.Metric), terminal.Clean(s.Start), terminal.Clean(s.Value), terminal.Clean(s.Unit), terminal.Clean(s.Origin), terminal.Clean(s.End), terminal.Clean(s.Type))
	case "markdown":
		var info []string
		if len(s.Extra) > 0 {
			raw, _ := json.Marshal(s.Extra)
			info = append(info, string(raw))
		}
		if len(s.Details) > 0 {
			raw, _ := json.Marshal(s.Details)
			info = append(info, string(raw))
		}
		_, err = fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s | %s |\n", s.ID, cell(s.Metric), cell(s.Start), cell(s.End), cell(s.reading()), cell(s.Origin), cell(s.Type), cell(strings.Join(info, " · ")))
	case "text":
		_, err = fmt.Fprintln(w, terminal.Safe(w, s.text()))
	}
	return err
}

type metricSet map[string]bool

func (o output) export(ctx context.Context, d document, w io.Writer, f filters, selected metricSet) error {
	first := true
	files := map[string]string{}
	var stage string
	var current *os.File
	var last string
	defer func() {
		if current != nil {
			_ = current.Close()
		}
		if stage != "" {
			_ = os.RemoveAll(stage)
		}
	}()
	err := d.scan(ctx, f, func(s sample) error {
		if len(selected) > 0 && !selected[s.Type] {
			return nil
		}
		if o.dir == "" {
			if first {
				first = false
				if err := o.header(w, s, f.id != "" || len(selected) == 1, f.id != ""); err != nil {
					return err
				}
			}
			return o.row(w, s)
		}
		if stage == "" {
			if err := os.MkdirAll(o.dir, 0700); err != nil {
				return err
			}
			var err error
			stage, err = os.MkdirTemp(o.dir, ".indexit-health-")
			if err != nil {
				return err
			}
		}
		// Most Apple exports group records by type. Hold at most one file open.
		if last != s.Type {
			if current != nil {
				if err := current.Close(); err != nil {
					return err
				}
			}
			name, exists := files[s.Type]
			mode := os.O_WRONLY | os.O_APPEND
			if !exists {
				if len(files) >= 4096 {
					return errors.New("too many Health metrics")
				}
				name = export.Filename(s.Type, s.Metric, "Health", o.format)
				files[s.Type] = name
				mode |= os.O_CREATE | os.O_EXCL
			}
			var err error
			current, err = os.OpenFile(filepath.Join(stage, name), mode, 0600)
			if err != nil {
				return err
			}
			if !exists {
				if err = o.header(current, s, true, f.id != ""); err != nil {
					return err
				}
			}
			last = s.Type
		}
		return o.row(current, s)
	})
	if err != nil {
		return err
	}
	if current == nil {
		return nil
	}
	if err = current.Close(); err != nil {
		return err
	}
	current = nil
	return publish(ctx, stage, o.dir, files)
}

func publish(ctx context.Context, stage, dir string, files map[string]string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	stage = filepath.Base(stage)
	for _, name := range files {
		if _, err := root.Lstat(name); err == nil {
			return fmt.Errorf("refusing to overwrite %s", name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var links []string
	for _, name := range files {
		err := ctx.Err()
		if err == nil {
			err = root.Link(filepath.Join(stage, name), name)
		}
		if err != nil {
			for _, link := range links {
				original, statErr := root.Lstat(filepath.Join(stage, link))
				if statErr != nil {
					err = errors.Join(err, statErr)
					continue
				}
				err = errors.Join(err, export.RemoveIfSame(root, link, original))
			}
			return err
		}
		links = append(links, name)
	}
	return nil
}
