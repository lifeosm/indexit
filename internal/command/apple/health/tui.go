package health

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"go.octolab.org/toolset/indexit/internal/terminal"
)

const pageSize = 50

type loaded struct {
	full    *sample
	metrics []*metric
	page    []sample
	start   int
	err     error
}

type tick struct{ since time.Time }
type browser struct {
	full                                           *sample
	ctx                                            context.Context
	workers                                        sync.WaitGroup
	d                                              document
	f                                              filters
	metrics, visible                               []*metric
	page                                           []sample
	marked, export                                 metricSet
	query, target, id                              string
	width, height, pos, index, offset, scroll, tab int
	demo, busy, searching, detail                  bool
	since                                          time.Time
	err                                            error
}

func browse(c *cobra.Command, d document, f filters, demo bool, o output) error {
	ctx, cancel := context.WithCancel(c.Context())
	target := terminal.Clean(o.dir)
	if target == "" {
		target = "stdout"
	}
	b := &browser{ctx: ctx, d: d, f: f, demo: demo, target: o.format + " → " + target, marked: metricSet{}}
	_, err := tea.NewProgram(b, tea.WithContext(ctx), tea.WithOutput(c.ErrOrStderr()), tea.WithoutSignalHandler()).Run()
	cancel()
	b.workers.Wait()
	if b.err != nil {
		return b.err
	}
	if err != nil {
		return err
	}
	if b.id != "" {
		f.id = b.id
	} else if len(b.export) == 0 {
		return nil
	}
	return o.export(c.Context(), d, c.OutOrStdout(), f, b.export)
}

func pulse(since time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tick{since} })
}

func (b *browser) run(load func() loaded) tea.Cmd {
	b.busy = true
	b.since = time.Now()
	ready := make(chan loaded, 1)
	b.workers.Go(func() { ready <- load() })
	return tea.Batch(func() tea.Msg { return <-ready }, pulse(b.since))
}

func (b *browser) Init() tea.Cmd {
	return b.run(func() loaded {
		cat := catalog{}
		err := b.d.scan(b.ctx, b.f, func(s sample) error {
			m, err := cat.add(s)
			if err != nil {
				return err
			}
			if len(m.preview) < pageSize {
				m.preview = append(m.preview, compact(s))
			}
			return nil
		})
		return loaded{metrics: cat.sorted(), err: err}
	})
}

// Avoid retaining device strings, workout trees and heartbeat series for every preview.
// The user can always fetch the full row from this same open document.
func compact(s sample) sample {
	value := s.Value
	if s.Family == "correlation" {
		value = s.reading()
	}
	if len(value) > 512 {
		value = strings.ToValidUTF8(value[:512], "") + "…"
	}
	return sample{ID: s.ID, Family: s.Family, Type: s.Type, Metric: s.Metric, Start: s.Start, End: s.End, Origin: s.Origin, Unit: s.Unit, Value: value}
}

func (b *browser) read() tea.Cmd {
	id := b.page[b.index].ID
	return b.run(func() loaded {
		var result loaded
		result.err = b.d.scan(b.ctx, filters{id: id}, func(s sample) error { result.full = &s; return nil })
		return result
	})
}

// Later pages are read on demand so a multi-year export needs no sample database.
func (b *browser) turn(start int) tea.Cmd {
	m := b.visible[b.pos]
	if start < 0 || start >= m.Count {
		return nil
	}
	b.index, b.scroll = 0, 0
	if start == 0 {
		b.page = m.preview
		b.offset = 0
		return nil
	}
	return b.run(func() loaded {
		result := loaded{start: start}
		done := errors.New("page complete")
		n := 0
		err := b.d.scan(b.ctx, b.f, func(s sample) error {
			if s.Type != m.Type {
				return nil
			}
			if n >= start {
				result.page = append(result.page, compact(s))
			}
			n++
			if len(result.page) == pageSize || n == m.Count {
				return done
			}
			return nil
		})
		if errors.Is(err, done) {
			err = b.d.unchanged()
		}
		if err == nil && len(result.page) == 0 {
			err = errors.New("the Health export changed, reopen the snapshot")
		}
		result.err = err
		return result
	})
}

func (b *browser) filter() {
	b.visible = nil
	b.pos = 0
	for _, m := range b.metrics {
		if b.tab != 0 && m.Family != families[b.tab-1] {
			continue
		}
		if strings.Contains(strings.ToLower(m.Type+" "+m.Family), strings.ToLower(b.query)) {
			b.visible = append(b.visible, m)
		}
	}
}

func (b *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case loaded:
		b.busy, b.err = false, k.err
		if k.err != nil {
			return b, tea.Quit
		}
		switch {
		case k.full != nil:
			b.full = k.full
			b.detail = true
		case k.page != nil:
			b.page, b.offset = k.page, k.start
		default:
			b.metrics = k.metrics
			b.filter()
		}
	case tick:
		if b.busy && k.since.Equal(b.since) {
			return b, pulse(b.since)
		}
	case tea.WindowSizeMsg:
		b.width, b.height = k.Width, k.Height
	case tea.PasteMsg:
		if b.searching {
			b.query += terminal.Clean(k.Content)
			b.filter()
		}
	case tea.KeyPressMsg:
		return b, b.key(k)
	}
	return b, nil
}

func (b *browser) key(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" || key == "q" && !b.searching {
		return tea.Quit
	}
	if b.busy {
		return nil
	}
	if b.searching {
		switch key {
		case "esc":
			b.searching = false
			b.query = ""
		case "enter":
			b.searching = false
			return nil
		case "backspace":
			_, n := utf8.DecodeLastRuneInString(b.query)
			b.query = b.query[:len(b.query)-n]
		default:
			b.query += terminal.Clean(k.Text)
		}
		b.filter()
		return nil
	}
	if key == "e" {
		switch {
		case b.page != nil:
			b.id = b.page[b.index].ID
		case len(b.marked) > 0:
			b.export = b.marked
		case len(b.visible) > 0:
			b.export = metricSet{b.visible[b.pos].Type: true}
		default:
			return nil
		}
		return tea.Quit
	}
	if b.detail {
		switch key {
		case "enter", "esc", "left", "h":
			b.full = nil
			b.detail = false
			b.scroll = 0
		case "j", "down":
			b.scroll = min(b.scroll+1, max(0, len(b.info(max(1, b.width)))-max(1, b.height-6)))
		case "k", "up":
			b.scroll = max(0, b.scroll-1)
		}
		return nil
	}
	if b.page == nil {
		switch key {
		case "/":
			b.searching = true
		case "tab", "shift+tab":
			step := 1
			if key == "shift+tab" {
				step = -1
			}
			b.tab = (b.tab + len(families) + 1 + step) % (len(families) + 1)
			b.filter()
		case "esc":
			b.query = ""
			b.tab = 0
			b.filter()
		case " ", "space":
			if len(b.visible) > 0 {
				id := b.visible[b.pos].Type
				if b.marked[id] {
					delete(b.marked, id)
				} else {
					b.marked[id] = true
				}
			}
		case "enter", "l", "right":
			if len(b.visible) > 0 {
				return b.turn(0)
			}
		default:
			move(&b.pos, len(b.visible), key)
		}
	} else {
		switch key {
		case "esc", "left", "h":
			b.page = nil
		case "enter", "right", "l":
			return b.read()
		case "pgdown", "]":
			return b.turn(b.offset + pageSize)
		case "pgup", "[":
			return b.turn(b.offset - pageSize)
		default:
			move(&b.index, len(b.page), key)
		}
	}
	return nil
}

func move(pos *int, n int, key string) {
	switch key {
	case "j", "down":
		*pos = min(*pos+1, max(0, n-1))
	case "k", "up":
		*pos = max(*pos-1, 0)
	case "g", "home":
		*pos = 0
	case "G", "end":
		*pos = max(0, n-1)
	}
}
