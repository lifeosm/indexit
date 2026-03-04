// Package syncstore validates and stores batches sent by an Octopus phone.
package syncstore

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"time"
)

const (
	Version    = 0
	MaxBytes   = 1 << 20
	MaxChanges = 512
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Batch struct {
	Version *int     `json:"version"`
	Stream  string   `json:"stream"`
	Seq     uint64   `json:"seq"`
	ID      string   `json:"batch"`
	Changes []Change `json:"changes"`
}

type Receipt struct {
	Version int    `json:"version"`
	Stream  string `json:"stream"`
	Seq     uint64 `json:"seq"`
	Batch   string `json:"batch"`
	Status  string `json:"status"`
}

type Change struct {
	Op     string          `json:"op"`
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Start  string          `json:"start,omitempty"`
	End    string          `json:"end,omitempty"`
	Zone   string          `json:"timeZone,omitempty"`
	Source string          `json:"source,omitempty"`
	Unit   string          `json:"unit,omitempty"`
	Value  json.RawMessage `json:"value,omitempty"`
}

func (b Batch) valid() bool {
	if b.Version == nil || *b.Version != Version || !uuid.MatchString(b.Stream) || !uuid.MatchString(b.ID) || b.Seq == 0 ||
		len(b.Changes) == 0 || len(b.Changes) > MaxChanges {
		return false
	}
	seen := make(map[string]bool, len(b.Changes))
	for _, c := range b.Changes {
		key := c.Type + "/" + c.ID
		if !c.valid() || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

var units = map[string]string{
	"bodyMass": "kg", "heartRate": "count/min", "respiratoryRate": "count/min",
	"oxygenSaturation": "%", "appleSleepingWristTemperature": "degC",
	"heartRateVariabilitySDNN": "ms", "heartRateVariabilityRMSSD": "ms",
	"sleepAnalysis": "",
}

func (c Change) valid() bool {
	unit, ok := units[c.Type]
	if !ok || !uuid.MatchString(c.ID) {
		return false
	}
	if c.Op == "remove" {
		return c.Start == "" && c.End == "" && c.Zone == "" && c.Source == "" && c.Unit == "" && len(c.Value) == 0
	}
	if c.Op != "put" || c.Unit != unit || !sourceAlias.MatchString(c.Source) ||
		len(c.Start) > 40 || len(c.End) > 40 || len(c.Zone) > 128 || len(c.Value) == 0 || string(c.Value) == "null" {
		return false
	}
	start, err := time.Parse(time.RFC3339Nano, c.Start)
	if err != nil {
		return false
	}
	end, err := time.Parse(time.RFC3339Nano, c.End)
	if err != nil || end.Before(start) {
		return false
	}
	if c.Zone != "" {
		if c.Zone == "Local" {
			return false
		}
		if _, err := time.LoadLocation(c.Zone); err != nil {
			return false
		}
	}
	if c.Type == "sleepAnalysis" {
		var value string
		return end.After(start) && json.Unmarshal(c.Value, &value) == nil &&
			slices.Contains([]string{"inBed", "awake", "asleepCore", "asleepREM", "asleepDeep", "asleepUnspecified"}, value)
	}
	var value float64
	return json.Unmarshal(c.Value, &value) == nil && !math.IsInf(value, 0) &&
		(c.Type != "oxygenSaturation" || (value >= 0 && value <= 100))
}

var sourceAlias = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var (
	ErrAuth     = errors.New("pairing credentials rejected")
	ErrConflict = errors.New("batch sequence or identity conflict")
	ErrInvalid  = errors.New("invalid batch")
)
