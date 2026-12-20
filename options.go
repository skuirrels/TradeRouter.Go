package traderouter

import (
	"math"
	"strings"
)

const (
	// DefaultSpeedKnots is the default vessel service speed (16 knots).
	DefaultSpeedKnots = 16.0
	// DefaultNetworkAccessWarningKm is the default distance threshold (50 km) before a sea route
	// emits a distance_warning when an endpoint lies far from the nearest maritime network node.
	DefaultNetworkAccessWarningKm = 50.0
)

// Options configures maritime sea route calculations.
// Always construct defaults with NewOptions so explicit zero values remain distinguishable.
type Options struct {
	Units                   DistanceUnit
	SpeedKnots              float64
	AppendOriginDestination bool
	Restrictions            map[string]struct{}
	AllowNorthwest          bool
	IncludePorts            bool
	PortParameters          *PortParameters
	ReturnPassages          bool
	ReturnSeaAreas          bool
	Algorithm               string
	NetworkAccessWarningKm  float64
}

// NewOptions returns Options initialized to TradeRouter defaults.
func NewOptions() *Options {
	return &Options{
		Units:                  UnitKm,
		SpeedKnots:             DefaultSpeedKnots,
		Restrictions:           make(map[string]struct{}),
		Algorithm:              "dijkstra",
		NetworkAccessWarningKm: DefaultNetworkAccessWarningKm,
	}
}

// UnitString returns the canonical string identifier for o.Units.
func (o *Options) UnitString() (string, error) {
	return o.Units.UnitString()
}

// SetUnitString parses unitStr and updates o.Units.
func (o *Options) SetUnitString(unitStr string) error {
	u, err := ParseDistanceUnit(unitStr)
	if err != nil {
		return err
	}
	o.Units = u
	return nil
}

// AddRestrictions inserts one or more passage identifiers into o.Restrictions.
func (o *Options) AddRestrictions(passages ...string) {
	if o.Restrictions == nil {
		o.Restrictions = make(map[string]struct{}, len(passages))
	}
	for _, p := range passages {
		o.Restrictions[strings.ToLower(strings.TrimSpace(p))] = struct{}{}
	}
}

// Clone returns an independent copy of o, preserving explicit zero values.
func (o *Options) Clone() (*Options, error) {
	if o == nil {
		return NewOptions(), nil
	}
	if o.Restrictions == nil {
		return nil, argErrorf("Restrictions cannot be nil.")
	}
	restrictions := make(map[string]struct{}, len(o.Restrictions))
	for r := range o.Restrictions {
		restrictions[r] = struct{}{}
	}
	return &Options{
		Units:                   o.Units,
		SpeedKnots:              o.SpeedKnots,
		AppendOriginDestination: o.AppendOriginDestination,
		Restrictions:            restrictions,
		AllowNorthwest:          o.AllowNorthwest,
		IncludePorts:            o.IncludePorts,
		PortParameters:          o.PortParameters.Clone(),
		ReturnPassages:          o.ReturnPassages,
		ReturnSeaAreas:          o.ReturnSeaAreas,
		Algorithm:               o.Algorithm,
		NetworkAccessWarningKm:  o.NetworkAccessWarningKm,
	}, nil
}

// ClosedPassages returns the lower-cased set of passages closed to the search:
// Restrictions, plus PassageNorthwest unless AllowNorthwest is true.
func (o *Options) ClosedPassages() (map[string]struct{}, error) {
	if o.Restrictions == nil {
		return nil, argErrorf("Restrictions cannot be nil.")
	}
	closed := make(map[string]struct{}, len(o.Restrictions)+1)
	for r := range o.Restrictions {
		closed[strings.ToLower(strings.TrimSpace(r))] = struct{}{}
	}
	if !o.AllowNorthwest {
		closed[PassageNorthwest] = struct{}{}
	}
	return closed, nil
}

// Validate checks all option fields that affect routing, timing, and passage selection.
func (o *Options) Validate() error {
	if !o.Units.IsValid() {
		return rangeErrorf("Units", "Unknown distance unit: %d.", o.Units)
	}
	if math.IsNaN(o.SpeedKnots) || math.IsInf(o.SpeedKnots, 0) || o.SpeedKnots <= 0 {
		return rangeErrorf("SpeedKnots", "Vessel speed must be finite and positive.")
	}
	if o.Restrictions == nil {
		return argErrorf("Restrictions cannot be nil.")
	}
	for r := range o.Restrictions {
		if strings.TrimSpace(r) == "" || !IsValidPassage(r) {
			return argErrorf("Unknown passage restriction '%s'. Use a value from ValidPassages().", r)
		}
	}
	if !strings.EqualFold(o.Algorithm, "dijkstra") && !strings.EqualFold(o.Algorithm, "astar") {
		return argErrorf("Unknown pathfinding algorithm '%s'. Expected 'dijkstra' or 'astar'.", o.Algorithm)
	}
	if math.IsNaN(o.NetworkAccessWarningKm) || o.NetworkAccessWarningKm < 0 {
		return rangeErrorf("NetworkAccessWarningKm", "Network access warning distance must be non-negative.")
	}
	return o.PortParameters.Validate()
}
