package box

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"go.octolab.org/toolset/indexit/internal/box"
)

func run(t *testing.T, args ...string) string {
	t.Helper()
	cmd := New()
	var out bytes.Buffer
	cmd.SetArgs(args)
	cmd.SetOut(&out)
	require.NoError(t, cmd.Execute())
	return out.String()
}

func TestCommandsAndBrowser(t *testing.T) {
	d := t.TempDir()
	note := filepath.Join(d, "note.md")
	audio := filepath.Join(d, "memo.m4a")
	full := filepath.Join(d, "full.it")
	light := filepath.Join(d, "copied.it")
	body := "# Title\x1b[31m\n" + strings.Repeat("line\n", 80)
	require.NoError(t, os.WriteFile(note, []byte(body), 0600))
	require.NoError(t, os.WriteFile(audio, []byte("\x00\xff\x01"), 0600))
	require.Empty(t, run(t, "pack", full, note, audio, "--entry", "note.md"))
	require.Empty(t, run(t, "copy", full, light, "--light"))
	require.Equal(t, body, run(t, "cat", light))
	require.Equal(t, "\x00\xff\x01", run(t, "cat", full, "memo.m4a"))
	require.Contains(t, run(t, "diff", full, light), `"same_uid":true`)
	require.Contains(t, run(t, "verify", light), `"omitted":1`)
	require.Contains(t, run(t, "show", light), `"entry":"note.md"`)
	require.Contains(t, run(t, "list", light, "-f", "tsv"), "memo.m4a\tfalse\t3\t")
	var row map[string]any
	require.NoError(t, json.Unmarshal([]byte(run(t, "list", light, "--present")), &row))
	require.Equal(t, "note.md", row["name"])
	require.Equal(t, true, row["entry"])
	a, err := box.Open(light)
	require.NoError(t, err)
	defer a.Close()
	b := newBrowser(a)
	key := func(r rune) tea.Cmd { _, cmd := b.Update(tea.KeyPressMsg{Code: r, Text: string(r)}); return cmd }
	for _, w := range []int{34, 43, 74, 100} {
		b.Update(tea.WindowSizeMsg{Width: w, Height: 18})
		text := ansi.Strip(b.render())
		require.Contains(t, text, "note.md")
		for _, line := range strings.Split(text, "\n") {
			require.LessOrEqual(t, ansi.StringWidth(line), w)
		}
	}
	require.Contains(t, ansi.Strip(b.render()), "Title [31m")
	key('k')
	require.Contains(t, b.render(), "Omitted")
	require.Nil(t, key('e'))
	require.Empty(t, b.selected)
	key('j')
	b.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	key('j')
	require.Equal(t, 1, b.scroll)
	require.NotNil(t, key('e'))
	require.Equal(t, "note.md", b.selected)
}

func TestInvalidPaths(t *testing.T) {
	d := t.TempDir()
	valid := filepath.Join(d, "full.it")
	note := filepath.Join(d, "index.md")
	require.NoError(t, os.WriteFile(note, []byte("# Title"), 0600))
	require.Empty(t, run(t, "pack", valid, note))
	bad := filepath.Join(d, "other.IT")
	require.NoError(t, os.Link(valid, bad))
	for _, args := range [][]string{
		{"pack", bad, note}, {"copy", bad, valid}, {"copy", valid, bad},
		{"diff", bad, valid}, {"diff", valid, bad}, {"list", bad},
		{"cat", bad}, {"show", bad}, {"verify", bad}, {"tui", bad},
	} {
		cmd := New()
		if args[0] == "tui" {
			cmd = TUI()
			args = args[1:]
		}
		var out, diag bytes.Buffer
		cmd.SetArgs(args)
		cmd.SetOut(&out)
		cmd.SetErr(&diag)
		cmd.SilenceUsage = true
		require.ErrorContains(t, cmd.Execute(), ".it extension")
		require.Empty(t, out.String())
	}
}

func TestBrowserPreviewLimitAndQuit(t *testing.T) {
	d := t.TempDir()
	note, path := filepath.Join(d, "index.md"), filepath.Join(d, "large.it")
	body := strings.Repeat("x", previewLimit-1) + "語tail"
	require.NoError(t, os.WriteFile(note, []byte(body), 0600))
	require.Empty(t, run(t, "pack", path, note))
	a, err := box.Open(path)
	require.NoError(t, err)
	defer a.Close()
	b := newBrowser(a)
	b.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	require.Contains(t, ansi.Strip(b.render()), "unchecked prefix")
	require.NotContains(t, strings.Join(b.lines, ""), "tail")
	require.NotContains(t, strings.Join(b.lines, ""), "�")
	require.NotContains(t, strings.Join(b.lines, ""), "Binary")
	_, quit := b.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	require.NotNil(t, quit)
	require.Empty(t, b.selected)
}

func TestBrowserPaging(t *testing.T) {
	d := t.TempDir()
	note, path := filepath.Join(d, "index.md"), filepath.Join(d, "memo.it")
	require.NoError(t, os.WriteFile(note, []byte(strings.Repeat("one line\n", 90)), 0600))
	require.Empty(t, run(t, "pack", path, note))
	a, err := box.Open(path)
	require.NoError(t, err)
	defer a.Close()
	b := newBrowser(a)
	b.Update(tea.WindowSizeMsg{Width: 100, Height: 18})
	b.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	require.Equal(t, b.rows()-1, b.scroll)
	offset := b.scroll
	for _, k := range []rune{tea.KeyEsc, tea.KeyLeft, tea.KeyUp, tea.KeyRight, tea.KeyRight} {
		b.Update(tea.KeyPressMsg{Code: k})
		require.Equal(t, offset, b.scroll)
	}
	b.Update(tea.WindowSizeMsg{Width: 108, Height: 22})
	require.Equal(t, offset, b.scroll)
	b.Update(tea.WindowSizeMsg{Width: 108, Height: 200})
	require.Zero(t, b.scroll)
}

func TestDisguisedBinary(t *testing.T) {
	d := t.TempDir()
	note, path := filepath.Join(d, "index.md"), filepath.Join(d, "binary.it")
	const raw = "H\x00i\x00"
	require.NoError(t, os.WriteFile(note, []byte(raw), 0600))
	require.Empty(t, run(t, "pack", path, note))
	require.Equal(t, raw, run(t, "cat", path))
	a, err := box.Open(path)
	require.NoError(t, err)
	defer a.Close()
	b := newBrowser(a)
	b.Update(tea.WindowSizeMsg{Width: 100, Height: 18})
	require.Contains(t, ansi.Strip(b.render()), "Binary")
}
