package health

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"go.octolab.org/toolset/indexit/internal/terminal"
)

var (
	rose  = lip.NewStyle().Foreground(lip.Color("#FF90A2")).Bold(true)
	dim   = lip.NewStyle().Foreground(lip.Color("#9CADC3"))
	mint  = lip.NewStyle().Foreground(lip.Color("#78DDC2"))
	focus = lip.NewStyle().Foreground(lip.Color("#1D2232")).Background(lip.Color("#FFA6B8")).Bold(true)
)

func fit(v string, w int) string {
	v = ansi.Truncate(v, w, "…")
	return v + strings.Repeat(" ", max(0, w-ansi.StringWidth(v)))
}

// A trace compares samples only within one unit and source, in file order.
func trace(rows []sample) string {
	if len(rows) < 2 {
		return ""
	}
	values := make([]float64, 0, len(rows))
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range rows {
		v, e := strconv.ParseFloat(s.Value, 64)
		if s.Family != "quantity" || s.Unit != rows[0].Unit || s.Origin != rows[0].Origin || e != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			return ""
		}
		values = append(values, v)
		lo, hi = min(v, lo), max(v, hi)
	}
	if hi == lo || math.IsInf(hi-lo, 0) {
		return ""
	}
	var b strings.Builder
	bars := []rune("▁▂▃▄▅▆▇█")
	for _, v := range values {
		b.WriteRune(bars[int(math.Round((v-lo)/(hi-lo)*7))])
	}
	return b.String()
}

func (b *browser) info(w int) []string {
	if len(b.visible) == 0 {
		return nil
	}
	var lines []string
	add := func(txt string, style lip.Style) {
		for _, line := range strings.Split(ansi.Hardwrap(terminal.Clean(txt), w, true), "\n") {
			lines = append(lines, style.Render(line))
		}
	}
	m := b.visible[b.pos]
	if b.page != nil {
		text := b.page[b.index].text()
		if b.full != nil {
			text = b.full.text()
		} else {
			text += "\n↵ Load full details"
		}
		if len(text) > 65536 {
			text = strings.ToValidUTF8(text[:65536], "") + "\n… export JSONL for full details"
		}
		for i, line := range strings.Split(text, "\n") {
			style := lip.NewStyle()
			switch i {
			case 0:
				style = rose
			case 1:
				style = dim
			case 2:
				style = mint
			}
			add(line, style)
		}
		return lines
	}
	add(m.Name+"   ·   "+m.Family, rose)
	add(m.Type, dim)
	add(fmt.Sprintf("%d samples   %s — %s", m.Count, m.From, m.To), mint)
	if len(m.Units) > 0 {
		add("Units    "+strings.Join(m.Units, " · "), lip.NewStyle())
	}
	if len(m.Origins) > 0 {
		add("Sources  "+strings.Join(m.Origins, " · "), lip.NewStyle())
	}
	rows := m.preview[:min(len(m.preview), w)]
	add("", dim)
	add(fmt.Sprintf("FIRST %d   /   XML ORDER", len(rows)), dim)
	if chart := trace(rows); chart != "" {
		add(chart, mint)
	}
	for _, s := range rows {
		if len(lines) > b.height {
			break
		}
		add(s.Start+"  "+s.reading(), lip.NewStyle())
	}
	return lines
}

func (b *browser) row(i, pos, w int) string {
	var label, tail string
	if b.page == nil {
		if i >= len(b.visible) {
			if i == 0 {
				return dim.Render(" No matching metrics")
			}
			return ""
		}
		m := b.visible[i]
		icon := "○"
		if b.marked[m.Type] {
			icon = "✓"
		}
		label = icon + " " + m.Name
		tail = fmt.Sprint(m.Count)
		if w >= 40 {
			tail = fmt.Sprintf("%-11s %s", m.Family, tail)
		}
	} else {
		if i >= len(b.page) {
			return ""
		}
		s := b.page[i]
		label = s.ID + "  " + s.Start
		tail = ansi.Truncate(terminal.Clean(s.reading()), w/2, "…")
	}
	body := fit(terminal.Clean(label), max(1, w-ansi.StringWidth(tail)-4)) + " " + tail + " "
	if i == pos {
		return focus.Render("› " + body)
	}
	return "  " + body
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
	title := " APPLE HEALTH"
	if b.demo {
		title += " / DEMO"
	}
	if b.busy {
		return rose.Render(title) + "\n\n" + mint.Render(fmt.Sprintf(" Reading samples · %ds", int(time.Since(b.since).Seconds()))) + dim.Render("   q cancel")
	}
	heading := rose.Render(title) + dim.Render("    "+b.target)
	pos, n := b.pos, len(b.visible)
	status := fmt.Sprintf(" %d marked · %d metrics", len(b.marked), n)
	var tabs string
	for i, name := range append([]string{"all"}, families...) {
		if i == b.tab {
			tabs += focus.Render(" " + name + " ")
		} else if w >= 80 {
			tabs += dim.Render(" " + name + " ")
		}
	}
	filter := " / Search metrics"
	if len(b.metrics) == 0 && !b.demo {
		filter = " No samples yet · Pair and sync Octopus"
	}
	if b.query != "" || b.searching {
		filter = " / " + b.query
	}
	if b.searching {
		filter += "▏"
	}
	help := " ↑↓ move   ↵ samples   Tab family   / search   space mark   e export metrics   q quit"
	if w < 85 {
		help = " ↵ open  / find  Tab group  ␣ mark  e export  q quit"
	}
	if w < 60 {
		help = " ↵ open / find ␣ mark e save q"
	}
	if b.searching {
		help = " ↵ accept   esc clear"
	}
	if b.page != nil {
		pos, n = b.index, len(b.page)
		m := b.visible[b.pos]
		tabs = mint.Render(fmt.Sprintf(" %s  ·  %d–%d / %d", terminal.Clean(m.Name), b.offset+1, b.offset+n, m.Count))
		filter = " [ previous    ] next"
		status = ""
		help = " ↵ details   [ ] page   esc metrics   e export one sample   q quit"
		if w < 66 {
			help = " ↵ read [] page esc back e one q"
		}
		if b.detail {
			help = " ↑↓ scroll   esc back   e export one sample   q quit"
			if w < 54 {
				help = " ↑↓ scroll esc back e one q"
			}
			filter = " " + b.page[pos].ID + " · sample details"
		}
	}
	rule := dim.Render(strings.Repeat("─", w))
	lines := []string{fit(heading, w), fit(tabs, w), fit(mint.Render(filter)+dim.Render(status), w), rule}
	rows := h - 6
	offset := min(max(0, pos-rows/2), max(0, n-rows))
	left := w
	if w >= 78 && !b.detail {
		left = min(54, w*46/100)
	}
	right := w
	if left < w {
		right = w - left - 3
	}
	info := b.info(right)
	scroll := min(b.scroll, max(0, len(info)-rows))
	for i := range rows {
		text := ""
		if scroll+i < len(info) {
			text = info[scroll+i]
		}
		if b.detail {
			lines = append(lines, fit(text, w))
			continue
		}
		line := fit(b.row(i+offset, pos, left), left)
		if left < w {
			line += dim.Render(" │ ") + fit(text, right)
		}
		lines = append(lines, line)
	}
	return strings.Join(append(lines, rule, fit(mint.Render(help), w)), "\n")
}
