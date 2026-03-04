package health

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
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

func fixture(t *testing.T, content string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "экспорт.xml")
	require.NoError(t, os.WriteFile(name, []byte(content), 0600))
	return name
}

func archive(t *testing.T, members map[string]string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "health.ZIP")
	f, err := os.Create(name)
	require.NoError(t, err)
	z := zip.NewWriter(f)
	for k, v := range members {
		w, e := z.CreateHeader(&zip.FileHeader{Name: k, Method: zip.Store})
		require.NoError(t, e)
		_, e = io.WriteString(w, v)
		require.NoError(t, e)
	}
	require.NoError(t, z.Close())
	require.NoError(t, f.Close())
	return name
}

func TestInputAndIDs(t *testing.T) {
	xml := fixture(t, example)
	zipName := archive(t, map[string]string{
		"apple_health_export/экспорт.xml":          example,
		"apple_health_export/экспорт_cda.xml":      "<ClinicalDocument/>",
		"apple_health_export/workout-routes/1.gpx": "<gpx/>",
		"misc.xml":         "<plist/>",
		"__MACOSX/foo.xml": example,
	})
	demo := ok(t, "list", "--demo")
	require.Equal(t, 28, strings.Count(demo, "\n"))
	for _, path := range []string{xml, filepath.Dir(xml), zipName} {
		require.Equal(t, demo, ok(t, "list", "--source", path))
		require.Equal(t, strings.Split(demo, "\n")[25]+"\n", ok(t, "show", "--source", path, "--id", "h26", "-f", "jsonl"))
	}
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(xml), "another.xml"), []byte(example), 0600))
	_, err := run(t, "list", "--source", filepath.Dir(xml))
	require.ErrorContains(t, err, "multiple")
	for _, src := range []string{archive(t, map[string]string{"1.xml": example, "2.xml": example}), fixture(t, "<ClinicalDocument/>"), fixture(t, example+"<HealthData/>"), fixture(t, "<HealthData><Record/></HealthData>")} {
		_, err = run(t, "metrics", "--source", src)
		require.Error(t, err)
	}
}

func TestFamiliesAndFilters(t *testing.T) {
	tree := ok(t, "tree", "--demo", "--ids")
	require.Contains(t, tree, "quantity · 21")
	require.Contains(t, tree, "HKCategoryTypeIdentifierSleepAnalysis")
	require.NotContains(t, tree, "Systolic")
	require.NotContains(t, ok(t, "tree", "--demo", "-L", "1"), "BodyMass")
	require.Equal(t, 5, strings.Count(ok(t, "tree", "--demo", "-L", "1", "-f", "jsonl"), "\n"))
	require.Equal(t, 8, strings.Count(ok(t, "metrics", "--demo"), "\n"))
	require.Contains(t, ok(t, "metrics", "--demo", "--query", "body", "-f", "tsv"), "HKQuantityTypeIdentifierBodyMass\tBodyMass\tquantity\t2\t2026-06-01\t2026-06-02\tkg, lb")
	require.Contains(t, ok(t, "list", "--demo", "--family", "category", "--from", "2026-06-02", "--to", "2026-06-02"), "AsleepCore")
	require.Contains(t, ok(t, "list", "--demo", "--metric", "HKQuantityTypeIdentifierStepCount", "--origin", "Phone", "--limit", "1", "-f", "tsv"), "h14\tStepCount")
	require.Contains(t, ok(t, "list", "--demo", "--metric", "bodymass", "--unit", "kg"), `"value":"68.20"`)
	require.Contains(t, ok(t, "show", "--demo", "--id", "h27"), "WorkoutStatistics")
	require.Contains(t, ok(t, "show", "--demo", "--id", "h28"), "appleStandHoursGoal")
	require.Contains(t, ok(t, "show", "--demo", "--id", "h26"), "118 mmHg")
	require.Empty(t, ok(t, "metrics", "--demo", "--family", "other"))
	for _, args := range []string{"show --demo", "list", "list --demo --source nope", "list --demo --from 2026-02-29", "list --demo --from 2026-03-03 --to 2026-01-01", "show --demo --id absent", "export --demo --limit -1", "export --demo --id=", "export --demo --output=", "export --demo --metric=", "metrics --demo --family unknown", "tree --demo -L 3"} {
		out, e := run(t, strings.Fields(args)...)
		require.Error(t, e, args)
		require.Empty(t, out)
	}
}

const custom = `<Record type="FutureType" startDate="2026-06-03 00:01:00 +1200" value="01.10" device="Watch" sourceName="A|B&#10;![](&lt;x&gt;)"><MetadataEntry key="dup" value="1"/><MetadataEntry key="dup" value="2"/></Record>`

func TestDataAndOutput(t *testing.T) {
	src := fixture(t, `<HealthData><Me secret="private"/><ClinicalRecord type="private"/>`+custom+`<ActivitySummary dateComponents="2026-06-04"/>`+custom+`</HealthData>`)
	rows := ok(t, "list", "--source", src, "--family", "other", "--from", "2026-06-03", "--to", "2026-06-03")
	require.NotContains(t, rows, "private")
	require.Contains(t, rows, `"id":"h3"`)
	require.Contains(t, rows, "+1200")
	require.Equal(t, 4, strings.Count(rows, "MetadataEntry"))
	require.Equal(t, 2, strings.Count(ok(t, "list", "--source", src, "--metric", "FutureType", "-f", "tsv"), "\n"))
	dir := t.TempDir()
	require.Empty(t, ok(t, "export", "--source", src, "-o", dir))
	files, err := filepath.Glob(filepath.Join(dir, "FutureType*.md"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	stat, err := os.Stat(files[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
	md, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(md), "# Apple Health"))
	require.Contains(t, string(md), "A&#124;B")
	require.NotContains(t, string(md), "![]")
	require.Contains(t, string(md), "| h3 |")
	require.NotContains(t, ok(t, "export", "--demo", "--frontmatter=false", "-f", "markdown"), "source: ")
	_, err = run(t, "export", "--source", src, "-o", dir)
	require.ErrorContains(t, err, "overwrite")
	after, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, md, after)
	require.Empty(t, ok(t, "export", "--source", src, "-o", dir, "-f", "jsonl"))
	files, err = filepath.Glob(filepath.Join(dir, "FutureType*.jsonl"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	raw, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, rows, string(raw))
}

func TestScanFailures(t *testing.T) {
	dir := t.TempDir()
	damaged := archive(t, map[string]string{"export.xml": example})
	data, err := os.ReadFile(damaged)
	require.NoError(t, err)
	data = bytes.Replace(data, []byte("Studio Watch"), []byte("Studio Earth"), 1)
	require.NoError(t, os.WriteFile(damaged, data, 0600))
	for _, src := range []string{damaged, fixture(t, strings.TrimSuffix(strings.TrimSpace(example), "</HealthData>")), fixture(t, "<HealthData>"+custom+strings.Repeat("<n>", 34))} {
		_, err = run(t, "export", "--source", src, "-o", dir)
		require.Error(t, err)
		entries, e := os.ReadDir(dir)
		require.NoError(t, e)
		require.Empty(t, entries)
	}
	ctx, cancel := context.WithCancel(t.Context())
	d, e := resolve(ctx, fixture(t, example), false)
	require.NoError(t, e)
	defer d.close()
	cancel()
	require.ErrorIs(t, d.scan(ctx, filters{}, nil), context.Canceled)
	require.NoError(t, os.WriteFile(d.file.Name(), nil, 0600))
	require.ErrorContains(t, d.scan(t.Context(), filters{}, nil), "changed")
}

func TestBrowser(t *testing.T) {
	src := fixture(t, "<HealthData>"+strings.Repeat(custom, 103)+"</HealthData>")
	d, e := resolve(t.Context(), src, false)
	require.NoError(t, e)
	defer d.close()
	b := &browser{ctx: t.Context(), d: d, width: 100, height: 22, marked: metricSet{}}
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
	require.True(t, b.marked["FutureType"])
	press('l')
	load(press(']'))
	load(press(']'))
	require.Len(t, b.page, 3)
	press('j')
	require.Empty(t, b.page[b.index].Details)
	load(press('l'))
	require.Len(t, b.full.Details, 2)
	require.Contains(t, ansi.Strip(b.render()), "h102")
	press('e')
	require.Equal(t, "h102", b.id)
	var buf bytes.Buffer
	require.NoError(t, (output{format: "jsonl"}).export(t.Context(), d, &buf, filters{id: b.id}, nil))
	require.True(t, json.Valid(buf.Bytes()))
	require.ErrorIs(t, d.scan(t.Context(), filters{}, func(sample) error { return io.ErrClosedPipe }), io.ErrClosedPipe)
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

func TestLocalizedFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Экспорт данных")
	require.NoError(t, os.Mkdir(sub, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(sub, "данные.xml"), []byte(example), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.xml"), nil, 0600))
	zipName := archive(t, map[string]string{"folder/health.xml": example, "misc.xml": "<<<"})
	for _, src := range []string{dir, zipName} {
		row := ok(t, "list", "--source", src, "--family", "activity", "--unit", "kcal", "-f", "tsv")
		require.Contains(t, row, "\t345\tkcal\t")
	}
}

func TestMarkdownDetails(t *testing.T) {
	body := ok(t, "show", "--demo", "--id", "h27", "-f", "markdown")
	require.Contains(t, body, "WorkoutStatistics")
	require.Contains(t, body, "2.4")
	require.Contains(t, body, "family: \"workout\"")
	require.Contains(t, ok(t, "export", "--demo", "--family", "activity", "-f", "markdown"), "appleExerciseTime")
}

func TestLegacySidecar(t *testing.T) {
	sidecar := `<?xml version="1.0" encoding="ISO-8859-1"?><ClinicalDocument/>`
	dir := filepath.Dir(fixture(t, example))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sidecar.xml"), []byte(sidecar), 0600))
	for _, src := range []string{dir, archive(t, map[string]string{"a.xml": example, "b.xml": sidecar})} {
		require.Equal(t, ok(t, "metrics", "--demo"), ok(t, "metrics", "--source", src))
	}
}

func TestSharedName(t *testing.T) {
	q, c := "HKQuantityTypeIdentifierDemo", "HKCategoryTypeIdentifierDemo"
	src := fixture(t, "<HealthData>"+strings.Replace(custom, "FutureType", q, 1)+strings.Replace(custom, "FutureType", c, 1)+"</HealthData>")
	md := ok(t, "export", "--source", src, "--metric", "Demo", "-f", "markdown")
	require.NotContains(t, md, "\nfamily: ")
	require.NotContains(t, md, "\ntype: ")
	require.Contains(t, md, q)
	require.Contains(t, md, c)
}

func TestElementLimitIncludesReadAhead(t *testing.T) {
	const start = `<Record type="Demo" startDate="2026-01-01" value="`
	const end = `"/>`
	for _, separator := range []string{"", "\n  "} {
		for _, size := range []int{maxElement, maxElement + 1} {
			row := start + strings.Repeat("v", size-len(start)-len(end)) + end
			src := fixture(t, "<HealthData>"+custom+separator+row+"</HealthData>")
			dir := t.TempDir()
			_, err := run(t, "export", "--source", src, "-o", dir, "-f", "jsonl")
			if size == maxElement {
				require.NoError(t, err)
				continue
			}
			require.ErrorContains(t, err, "8 MiB")
			files, e := os.ReadDir(dir)
			require.NoError(t, e)
			require.Empty(t, files)
		}
	}
}
