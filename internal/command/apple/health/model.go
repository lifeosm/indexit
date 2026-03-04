package health

import (
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

var families = []string{"quantity", "category", "correlation", "workout", "activity", "other"}
var prefixes = []string{"HKQuantityTypeIdentifier", "HKCategoryTypeIdentifier", "HKCorrelationTypeIdentifier", "HKWorkoutActivityType"}

type filters struct {
	id, metric, family, query, origin, unit, from, to string
	limit                                             int
}

type sample struct {
	ID      string            `json:"id"`
	Family  string            `json:"family"`
	Metric  string            `json:"metric"`
	Type    string            `json:"type"`
	Start   string            `json:"start"`
	End     string            `json:"end,omitempty"`
	Value   string            `json:"value,omitempty"`
	Unit    string            `json:"unit,omitempty"`
	Origin  string            `json:"origin,omitempty"`
	Version string            `json:"source_version,omitempty"`
	Created string            `json:"created,omitempty"`
	Device  string            `json:"device,omitempty"`
	Extra   map[string]string `json:"attributes,omitempty"`
	Details []detail          `json:"details,omitempty"`
}

type detail struct {
	Element    string            `json:"element"`
	Attributes map[string]string `json:"attributes"`
	Children   []detail          `json:"children,omitempty"`
}

func (f filters) match(s sample) bool {
	return (f.id == "" || f.id == s.ID) && (f.family == "" || f.family == s.Family) &&
		(f.metric == "" || strings.EqualFold(f.metric, s.Metric) || f.metric == s.Type) &&
		(f.origin == "" || f.origin == s.Origin) && (f.unit == "" || f.unit == s.Unit) &&
		(f.from == "" || s.Start[:10] >= f.from) && (f.to == "" || s.Start[:10] <= f.to) &&
		(f.query == "" || strings.Contains(strings.ToLower(s.Type), f.query))
}

func parse(dec *xml.Decoder, t xml.StartElement, ordinal int) (sample, error) {
	s := sample{ID: "h" + strconv.Itoa(ordinal)}
	for _, a := range t.Attr {
		switch a.Name.Local {
		case "type", "workoutActivityType":
			s.Type = a.Value
		case "startDate", "dateComponents":
			s.Start = a.Value
		case "endDate":
			s.End = a.Value
		case "value":
			s.Value = a.Value
		case "unit":
			s.Unit = a.Value
		case "sourceName":
			s.Origin = a.Value
		case "sourceVersion":
			s.Version = a.Value
		case "device":
			s.Device = a.Value
		case "creationDate":
			s.Created = a.Value
		default:
			if s.Extra == nil {
				s.Extra = map[string]string{}
			}
			s.Extra[a.Name.Local] = a.Value
		}
	}
	s.Family = "other"
	switch t.Name.Local {
	case "ActivitySummary":
		s.Family = "activity"
		s.Type = "ActivitySummary"
		s.Value = s.Extra["activeEnergyBurned"]
		s.Unit = s.Extra["activeEnergyBurnedUnit"]
	case "Workout":
		s.Family = "workout"
		s.Value = s.Extra["duration"]
		s.Unit = s.Extra["durationUnit"]
	case "Correlation":
		s.Family = "correlation"
	default:
		if strings.HasPrefix(s.Type, prefixes[0]) {
			s.Family = "quantity"
		}
		if strings.HasPrefix(s.Type, prefixes[1]) {
			s.Family = "category"
		}
	}
	s.Metric = s.Type
	for _, p := range prefixes {
		if strings.HasPrefix(s.Type, p) && len(s.Type) > len(p) {
			s.Metric = strings.TrimPrefix(s.Type, p)
			break
		}
	}
	if len(s.Type) > 512 || len(s.Unit) > 512 || len(s.Origin) > 4096 || len(s.Start) > 128 || len(s.End) > 128 {
		return s, errors.New("invalid oversized metric, unit, origin or start date")
	}
	if s.Type == "" {
		return s, errors.New("missing metric type")
	}
	if len(s.Start) < 10 {
		return s, errors.New("missing start day")
	}
	if _, err := time.Parse(time.DateOnly, s.Start[:10]); err != nil {
		return s, errors.New("invalid start day")
	}
	var err error
	s.Details, err = children(dec, 0)
	return s, err
}

// Keep repeated metadata keys, workout statistics, and nested correlation records in XML order.
func children(dec *xml.Decoder, depth int) ([]detail, error) {
	if depth > 32 {
		return nil, errors.New("excessive XML nesting")
	}
	var result []detail
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return result, nil
		case xml.StartElement:
			item := detail{Element: t.Name.Local, Attributes: map[string]string{}}
			for _, a := range t.Attr {
				item.Attributes[a.Name.Local] = a.Value
			}
			item.Children, err = children(dec, depth+1)
			if err != nil {
				return nil, err
			}
			result = append(result, item)
		}
	}
}

func (s sample) reading() string {
	if s.Value != "" {
		return strings.TrimSpace(s.Value + " " + s.Unit)
	}
	if s.Family == "correlation" {
		var parts []string
		for _, d := range s.Details {
			if d.Element == "Record" {
				parts = append(parts, d.Attributes["value"]+" "+d.Attributes["unit"])
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " · ")
		}
	}
	return "—"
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
