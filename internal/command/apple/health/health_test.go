package health

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"go.octolab.org/toolset/indexit/internal/command/apple/health/internal/syncstore"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	c := New()
	var w bytes.Buffer
	c.SetOut(&w)
	c.SetErr(io.Discard)
	c.SilenceUsage = true
	c.SetArgs(args)
	err := c.ExecuteContext(t.Context())
	return w.String(), err
}

func ok(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run(t, args...)
	require.NoError(t, err)
	return out
}

func TestOctopusCommands(t *testing.T) {
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	store, err := healthStore()
	require.NoError(t, err)
	require.Empty(t, ok(t, "list"))
	stream, token, err := store.Pair()
	require.NoError(t, err)
	version := syncstore.Version
	const sampleID = "00000000-0000-4000-8000-000000000001"
	batch := syncstore.Batch{
		Version: &version, Stream: stream, Seq: 1, ID: "00000000-0000-4000-8000-000000000002",
		Changes: []syncstore.Change{{
			Op: "put", Type: "bodyMass", ID: sampleID, Start: "2026-06-03T07:00:00+03:00",
			End: "2026-06-03T07:00:00+03:00", Zone: "Europe/Moscow", Source: "scale-1",
			Unit: "kg", Value: json.RawMessage("71.402"),
		}},
	}
	payload, err := json.Marshal(batch)
	require.NoError(t, err)
	_, err = store.Apply(token, payload, batch)
	require.NoError(t, err)

	list := ok(t, "list", "--metric", "BodyMass", "--origin", "scale-1", "--from", "2026-06-03", "--to", "2026-06-03")
	require.Equal(t, list, ok(t, "list", "--synced"))
	var row sample
	require.NoError(t, json.Unmarshal([]byte(list), &row))
	require.Equal(t, stream+"/"+sampleID, row.ID)
	require.Equal(t, "71.402", row.Value)
	require.Equal(t, "kg", row.Unit)
	require.Equal(t, "Europe/Moscow", row.Extra["time_zone"])
	require.Empty(t, ok(t, "list", "--to", "2026-06-02"))
	require.Contains(t, ok(t, "metrics"), `"count":1`)
	require.Contains(t, ok(t, "tree", "-L", "1"), "quantity · 1")
	show := ok(t, "show", "--id", row.ID, "-f", "markdown")
	require.Contains(t, show, `source: "Octopus"`)
	require.Contains(t, show, "2026-06-03T07:00:00+03:00")
	require.Contains(t, ok(t, "show", "--id", row.ID, "-f", "tsv"), "\t71.402\tkg\tscale-1\t")

	dir := t.TempDir()
	require.Empty(t, ok(t, "export", "-o", dir))
	files, err := filepath.Glob(filepath.Join(dir, "BodyMass*.md"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	stat, err := os.Stat(files[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
	_, err = run(t, "export", "-o", dir)
	require.ErrorContains(t, err, "overwrite")
	require.NotContains(t, ok(t, "export", "-f", "markdown", "--frontmatter=false"), "source: ")
}

func TestDemoAndSourceFlags(t *testing.T) {
	require.Contains(t, ok(t, "show", "--demo", "--id", "h1", "-f", "markdown"), `source: "Demo"`)
	_, err := run(t, "list", "--demo", "--synced")
	require.Error(t, err)
	_, err = run(t, "list", "--source", "export.zip")
	require.ErrorContains(t, err, "unknown flag: --source")
}

func TestBrowser(t *testing.T) {
	rows := make([]sample, 103)
	for i := range rows {
		rows[i] = demoSamples[0]
		rows[i].ID = fmt.Sprintf("watch/%03d", i)
		rows[i].Extra = map[string]string{"time_zone": "Europe/Moscow"}
	}
	scan := func(_ context.Context, f filters, visit func(sample) error) error {
		for _, row := range rows {
			if f.match(row) {
				if err := visit(row); err != nil {
					return err
				}
			}
		}
		return nil
	}
	b := &browser{ctx: t.Context(), scan: scan, width: 100, height: 22, marked: metricSet{}}
	load := func(cmd tea.Cmd) {
		batch := cmd().(tea.BatchMsg)
		msg := batch[0]()
		_, _ = b.Update(msg)
		require.NoError(t, b.err)
	}
	load(b.Init())
	require.Len(t, b.visible[0].preview, pageSize)
	require.Contains(t, ansi.Strip(b.render()), "103 samples")
	press := func(r rune) tea.Cmd { return b.key(tea.KeyPressMsg{Code: r, Text: string(r)}) }
	press(' ')
	require.True(t, b.marked["HKQuantityTypeIdentifierHeartRate"])
	press('l')
	load(press(']'))
	load(press(']'))
	require.Len(t, b.page, 3)
	press('j')
	require.Empty(t, b.page[b.index].Extra)
	load(press('l'))
	require.Equal(t, "Europe/Moscow", b.full.Extra["time_zone"])
	require.Contains(t, ansi.Strip(b.render()), "watch/101")
	press('e')
	require.Equal(t, "watch/101", b.id)
	var buf bytes.Buffer
	require.NoError(t, (output{format: "jsonl"}).export(t.Context(), scan, &buf, filters{id: b.id}, nil))
	require.True(t, json.Valid(buf.Bytes()))
}

func TestTrace(t *testing.T) {
	a := sample{Family: "quantity", Value: "1", Unit: "kg"}
	b := a
	b.Value = "2"
	require.Equal(t, "▁█", trace([]sample{a, b}))
	b.Unit = "lb"
	require.Empty(t, trace([]sample{a, b}))
	b.Unit = "kg"
	b.Origin = "Phone"
	require.Empty(t, trace([]sample{a, b}))
}
