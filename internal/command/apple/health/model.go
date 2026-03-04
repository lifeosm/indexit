package health

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var families = []string{"quantity", "category"}

type sampleScan func(context.Context, filters, func(sample) error) error

type filters struct {
	id, metric, family, query, origin, unit, from, to string
	limit                                             int
}

type sample struct {
	ID     string            `json:"id"`
	Family string            `json:"family"`
	Metric string            `json:"metric"`
	Type   string            `json:"type"`
	Start  string            `json:"start"`
	End    string            `json:"end,omitempty"`
	Value  string            `json:"value,omitempty"`
	Unit   string            `json:"unit,omitempty"`
	Origin string            `json:"origin,omitempty"`
	Extra  map[string]string `json:"attributes,omitempty"`
}

func (f filters) match(s sample) bool {
	return (f.id == "" || f.id == s.ID) && (f.family == "" || f.family == s.Family) &&
		(f.metric == "" || strings.EqualFold(f.metric, s.Metric) || f.metric == s.Type) &&
		(f.origin == "" || f.origin == s.Origin) && (f.unit == "" || f.unit == s.Unit) &&
		(f.from == "" || s.Start[:10] >= f.from) && (f.to == "" || s.Start[:10] <= f.to) &&
		(f.query == "" || strings.Contains(strings.ToLower(s.Type), f.query))
}

func (s sample) reading() string {
	if s.Value == "" {
		return "—"
	}
	return strings.TrimSpace(s.Value + " " + s.Unit)
}

type metric struct {
	Type    string   `json:"type"`
	Family  string   `json:"family"`
	Name    string   `json:"metric"`
	Count   int      `json:"count"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Units   []string `json:"units"`
	Origins []string `json:"origins"`
	preview []sample
}

type catalog map[string]*metric

func (cat catalog) add(s sample) (*metric, error) {
	m := cat[s.Type]
	if m == nil {
		if len(cat) >= 4096 {
			return nil, errors.New("too many Health metrics")
		}
		m = &metric{Type: s.Type, Name: s.Metric, Family: s.Family, From: s.Start[:10], Units: []string{}, Origins: []string{}}
		cat[s.Type] = m
	}
	m.Count++
	m.From = min(m.From, s.Start[:10])
	m.To = max(m.To, s.Start[:10])
	if s.Unit != "" && !slices.Contains(m.Units, s.Unit) {
		m.Units = append(m.Units, s.Unit)
	}
	if s.Origin != "" && !slices.Contains(m.Origins, s.Origin) {
		m.Origins = append(m.Origins, s.Origin)
	}
	if len(m.Units) > 1024 || len(m.Origins) > 4096 {
		return nil, fmt.Errorf("too many distinct units or sources in one metric")
	}
	return m, nil
}

func (cat catalog) sorted() []*metric {
	rows := make([]*metric, 0, len(cat))
	for _, m := range cat {
		rows = append(rows, m)
	}
	slices.SortFunc(rows, func(a, b *metric) int {
		if a.Family != b.Family {
			return slices.Index(families, a.Family) - slices.Index(families, b.Family)
		}
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.Type, b.Type)
	})
	return rows
}
