package traderouter

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Port represents a maritime port from the World Ports dataset.
type Port struct {
	PortCode     string
	Name         string
	Country      string
	TerminalFlag float64
	ToCountries  []string
	Coordinate   Coordinate
	Share        *float64
}

// IsTerminal reports whether this port is a major container or cargo terminal (TerminalFlag >= 1.0).
func (p *Port) IsTerminal() bool {
	return p != nil && p.TerminalFlag >= 1.0
}

// WithShare returns an independent copy of p with Share set to share.
func (p *Port) WithShare(share float64) *Port {
	c := p.clone()
	if c.ToCountries == nil {
		c.ToCountries = []string{}
	}
	c.Share = &share
	return c
}

// clone returns a copy of p that shares no mutable state with it, or nil when p is nil.
func (p *Port) clone() *Port {
	if p == nil {
		return nil
	}
	c := *p
	if p.ToCountries != nil {
		c.ToCountries = append(make([]string, 0, len(p.ToCountries)), p.ToCountries...)
	}
	c.Share = copyFloatPtr(p.Share)
	return &c
}

func clonePorts(ports []*Port) []*Port {
	if ports == nil {
		return nil
	}
	out := make([]*Port, len(ports))
	for i, p := range ports {
		out[i] = p.clone()
	}
	return out
}

type portWire struct {
	PortCode     string   `json:"port"`
	Name         string   `json:"name"`
	Country      string   `json:"cty"`
	TerminalFlag float64  `json:"t"`
	ToCountries  []string `json:"to_cty"`
	Longitude    float64  `json:"x"`
	Latitude     float64  `json:"y"`
	Share        *float64 `json:"share,omitempty"`
}

// MarshalJSON encodes Port using the exact field names expected by GeoJSON consumers.
// to_cty is always emitted as a JSON array (never null or omitted).
func (p Port) MarshalJSON() ([]byte, error) {
	to := p.ToCountries
	if to == nil {
		to = []string{}
	}
	return json.Marshal(portWire{
		PortCode:     p.PortCode,
		Name:         p.Name,
		Country:      p.Country,
		TerminalFlag: p.TerminalFlag,
		ToCountries:  to,
		Longitude:    p.Coordinate.Longitude,
		Latitude:     p.Coordinate.Latitude,
		Share:        p.Share,
	})
}

// UnmarshalJSON decodes Port from its wire JSON shape.
func (p *Port) UnmarshalJSON(data []byte) error {
	var w portWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	to := w.ToCountries
	if to == nil {
		to = []string{}
	}
	p.PortCode = w.PortCode
	p.Name = w.Name
	p.Country = w.Country
	p.TerminalFlag = w.TerminalFlag
	p.ToCountries = to
	p.Coordinate = Coordinate{Longitude: w.Longitude, Latitude: w.Latitude}
	p.Share = w.Share
	return nil
}

// PortProps specifies a preferred port with a selection share weight and optional custom properties.
type PortProps struct {
	PortID string
	Share  float64
	Props  map[string]any
}

// NewPortProps validates and constructs a PortProps entry.
func NewPortProps(portID string, share float64, props map[string]any) (*PortProps, error) {
	pp := &PortProps{PortID: portID, Share: share, Props: props}
	if err := pp.validate(); err != nil {
		return nil, err
	}
	return pp, nil
}

func (pp *PortProps) validate() error {
	if strings.TrimSpace(pp.PortID) == "" {
		return argErrorf("PortId cannot be null or whitespace.")
	}
	if math.IsNaN(pp.Share) || math.IsInf(pp.Share, 0) || pp.Share <= 0 {
		return rangeErrorf("share", "Share must be finite and greater than zero: %v", pp.Share)
	}
	return nil
}

// TryGetCoordinate returns the custom coordinate specified by 'x' and 'y' in Props, if present and usable.
func (pp *PortProps) TryGetCoordinate() (*Coordinate, error) {
	if pp == nil || pp.Props == nil {
		return nil, nil
	}
	xObj, hasX := pp.Props["x"]
	yObj, hasY := pp.Props["y"]
	if !hasX || !hasY {
		return nil, nil
	}
	lon, okX := toFloat64(xObj)
	lat, okY := toFloat64(yObj)
	if !okX || !okY {
		return nil, nil
	}
	c := Coordinate{Longitude: lon, Latitude: lat}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
