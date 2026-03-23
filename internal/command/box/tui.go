package box

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"go.octolab.org/toolset/indexit/internal/box"
	"go.octolab.org/toolset/indexit/internal/terminal"
)

const previewLimit = 32 << 10

type browser struct {
	a                          *box.Archive
	width, height, pos, scroll int
	expanded                   bool
	lines                      []string
	selected                   string
}

func TUI() *cobra.Command {
	return reading("box BOX.it", "Browse the default entry, files and omitted members", cobra.ExactArgs(1), func(c *cobra.Command, a *box.Archive, _ []string) error {
		if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
			return errors.New("TUI needs a terminal on stdin and stderr")
		}
		b := newBrowser(a)
		_, err := tea.NewProgram(b, tea.WithContext(c.Context()), tea.WithOutput(c.ErrOrStderr()), tea.WithoutSignalHandler()).Run()
		if err != nil || b.selected == "" {
			return err
		}
		return emit(c.Context(), c.OutOrStdout(), a, b.selected)
	})
}

func newBrowser(a *box.Archive) *browser {
	b := &browser{a: a}
	for i, f := range a.Files {
		if f.Name == a.Entry {
			b.pos = i
		}
	}
	return b
}

func (b *browser) Init() tea.Cmd { return nil }

func (b *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		b.width, b.height = m.Width, m.Height
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+c", "q":
			return b, tea.Quit
		case "esc", "left", "h":
			if !b.expanded {
				return b, nil
			}
			b.expanded = false
		case "enter", "tab":
			b.expanded = !b.expanded
		case "right", "l":
			if b.expanded {
				return b, nil
			}
			b.expanded = true
		case "down", "j":
			return b.move(1)
		case "up", "k":
			return b.move(-1)
		case "pgdown", " ", "space":
			return b.pan(max(1, b.height-7))
		case "pgup":
			return b.pan(-max(1, b.height-7))
		case "e":
			f := b.a.Files[b.pos]
			if f.Present {
				b.selected = f.Name
				return b, tea.Quit
			}
			return b, nil
		default:
			return b, nil
		}
	default:
		return b, nil
	}
	b.refresh()
	return b, nil
}

func (b *browser) move(by int) (tea.Model, tea.Cmd) {
	if b.expanded {
		return b.pan(by)
	}
	next := min(len(b.a.Files)-1, max(0, b.pos+by))
	if b.pos == next {
		return b, nil
	}
	b.pos, b.scroll = next, 0
	b.refresh()
	return b, nil
}

func (b *browser) pan(by int) (tea.Model, tea.Cmd) {
	b.scroll = max(0, min(b.scroll+by, len(b.lines)-b.rows()))
	return b, nil
}

var (
	amber  = lip.NewStyle().Foreground(lip.Color("#F4BF75")).Bold(true)
	muted  = lip.NewStyle().Foreground(lip.Color("#98ABC2"))
	aqua   = lip.NewStyle().Foreground(lip.Color("#72DECB"))
	active = lip.NewStyle().Background(lip.Color("#72DECB")).Foreground(lip.Color("#112B32")).Bold(true)
)

func fit(s string, w int) string {
	line := ansi.Truncate(s, w, "…")
	return line + strings.Repeat(" ", max(0, w-ansi.StringWidth(line)))
}

func (b *browser) rows() int { return max(1, b.height-6) }

func (b *browser) split() int {
	if b.expanded {
		return 0
	}
	if b.width < 74 {
		return b.width
	}
	return min(40, b.width/3)
}

func (b *browser) refresh() {
	b.lines = nil
	w := b.width
	if !b.expanded {
		w -= b.split() + 3
	}
	if w < 10 {
		return
	}
	// Reflow on resize or layout changes, keeping the current line in range.
	defer b.pan(0)
	f := b.a.Files[b.pos]
	add := func(s string, style lip.Style) {
		for _, line := range strings.Split(ansi.Hardwrap(s, w, true), "\n") {
			b.lines = append(b.lines, style.Render(line))
		}
	}
	add(f.Name, amber)
	add(fmt.Sprintf("%d bytes   ·   SHA-256", f.Size), muted)
	add(f.SHA256, muted)
	add("", muted)
	switch {
	case !f.Present:
		add("○ Omitted from this copy\nUse a full copy with the same UID and digest.", amber)
	case !f.Text():
		add("◆ Binary member\nPipe with e or box cat to read the bytes.", aqua)
	default:
		data, err := b.a.Preview(f.Name, previewLimit)
		if err != nil {
			add(terminal.Clean(err.Error()), amber)
			return
		}
		if f.Size > previewLimit {
			add("First 32 KiB · unchecked prefix", amber)
			// The byte limit can split the final rune of a valid document.
			for i := max(0, len(data)-utf8.UTFMax+1); i < len(data); i++ {
				if utf8.RuneStart(data[i]) && !utf8.FullRune(data[i:]) {
					data = data[:i]
					break
				}
			}
		}
		if !displayable(data) {
			add("◆ Binary or non-UTF-8 data\nPipe with e or box cat to read the bytes.", aqua)
			return
		}
		text := string(data)
		for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			style := lip.NewStyle()
			switch {
			case strings.HasPrefix(line, "#"):
				style = aqua
			case strings.Contains(line, " --> "), line == "---", line == "WEBVTT":
				style = muted
			}
			add(terminal.Clean(line), style)
		}
	}
}

func (b *browser) item(i, w int) string {
	if i >= len(b.a.Files) {
		return strings.Repeat(" ", w)
	}
	f := b.a.Files[i]
	icon := "  • "
	switch {
	case !f.Present:
		icon = "  ○ "
	case f.Name == b.a.Entry:
		icon = "  ★ "
	case !f.Text():
		icon = "  ◆ "
	}
	style := lip.NewStyle()
	if !f.Present {
		style = muted
	}
	if i == b.pos {
		style = active
		icon = "›" + icon[1:]
	}
	return style.Render(fit(icon+f.Name, w))
}

func (b *browser) View() tea.View {
	v := tea.NewView(b.render())
	v.AltScreen = true
	return v
}

func (b *browser) render() string {
	w, h := b.width, b.height
	if w < 34 || h < 10 {
		return "Resize to 34 × 10 or larger · q"
	}
	n := count(b.a.Files)
	title := active.Render(" BOX ") + amber.Render(fmt.Sprintf("  %d/%d local", n, len(b.a.Files))) + muted.Render("   uid "+b.a.UID)
	status := fmt.Sprintf(" %d/%d  %s", b.pos+1, len(b.a.Files), b.a.Files[b.pos].Name)
	if !b.a.Files[b.pos].Present {
		status = " ○ OMITTED  " + status
	}
	left := b.split()
	rule := muted.Render(strings.Repeat("─", w))
	help := " ↑↓ files   ↵ expand   e emit   q quit"
	if b.expanded {
		help = " ↑↓ scroll   ↵ back   e emit   q quit"
	}
	if w < 52 {
		help = " ↑↓  ↵ view/back   e emit   q quit"
	}
	if !b.a.Files[b.pos].Present {
		help = strings.ReplaceAll(help, "e emit", "○ absent")
	}
	if w >= 62 && left < w {
		help += "   PgUp/PgDn scroll"
	}
	result := []string{fit(title, w), rule, fit(aqua.Render(status), w)}
	offset := max(0, min(b.pos-b.rows()/2, len(b.a.Files)-b.rows()))
	for i := range b.rows() {
		line := ""
		if left > 0 {
			line = b.item(offset+i, left)
		}
		if left < w {
			if left > 0 {
				line += muted.Render(" │ ")
			}
			text := ""
			if i+b.scroll < len(b.lines) {
				text = b.lines[i+b.scroll]
			}
			line += fit(text, w-ansi.StringWidth(line))
		}
		result = append(result, line)
	}
	legend := " ★ entry   ◆ binary   ○ omitted"
	if left < w {
		legend += fmt.Sprintf("   ·   lines %d–%d / %d", b.scroll+1, min(len(b.lines), b.scroll+b.rows()), len(b.lines))
	}
	return strings.Join(append(result, fit(muted.Render(legend), w), rule, fit(aqua.Render(help), w)), "\n")
}
