package traderouter

import (
	"context"
	"math"
)

// RoadRoutingMode controls how road legs choose between a configured provider and the built-in estimate.
type RoadRoutingMode int

const (
	RoadRoutingPreferNetworkThenEstimate RoadRoutingMode = iota
	RoadRoutingRequireNetwork
	RoadRoutingEstimateOnly
)

// IsValid reports whether m is a defined RoadRoutingMode.
func (m RoadRoutingMode) IsValid() bool {
	return m >= RoadRoutingPreferNetworkThenEstimate && m <= RoadRoutingEstimateOnly
}

// RoadDurationMode controls how travelling time is calculated for road legs.
type RoadDurationMode int

const (
	RoadDurationConfiguredSpeed RoadDurationMode = iota
	RoadDurationRouteDurationWhenAvailable
)

// IsValid reports whether m is a defined RoadDurationMode.
func (m RoadDurationMode) IsValid() bool {
	return m >= RoadDurationConfiguredSpeed && m <= RoadDurationRouteDurationWhenAvailable
}

// RailRoutingMode controls whether rail legs use the embedded NARN network or great-circle distance.
type RailRoutingMode int

const (
	RailRoutingPreferNetworkThenGreatCircle RailRoutingMode = iota
	RailRoutingGreatCircleOnly
)

// IsValid reports whether m is a defined RailRoutingMode.
func (m RailRoutingMode) IsValid() bool {
	return m >= RailRoutingPreferNetworkThenGreatCircle && m <= RailRoutingGreatCircleOnly
}

// RoadRouteStatus describes the outcome of asking an external provider to route one road leg.
type RoadRouteStatus int

const (
	RoadRouteSuccess RoadRouteStatus = iota
	RoadRouteOutsideCoverage
	RoadRouteNoRoute
	RoadRouteUnavailable
)

// IsValid reports whether s is a defined RoadRouteStatus.
func (s RoadRouteStatus) IsValid() bool {
	return s >= RoadRouteSuccess && s <= RoadRouteUnavailable
}

// String returns the canonical status name.
func (s RoadRouteStatus) String() string {
	switch s {
	case RoadRouteSuccess:
		return "Success"
	case RoadRouteOutsideCoverage:
		return "OutsideCoverage"
	case RoadRouteNoRoute:
		return "NoRoute"
	case RoadRouteUnavailable:
		return "Unavailable"
	default:
		return ""
	}
}

// RoadRouteRequest is the resolved input passed to a RoadRouteProvider.
type RoadRouteRequest struct {
	Sequence int
	From     ResolvedLocation
	To       ResolvedLocation
}

// RoadRouteResult is the typed outcome returned by a RoadRouteProvider.
type RoadRouteResult struct {
	Status        RoadRouteStatus
	DistanceKm    *float64
	DurationHours *float64
	Geometry      []Coordinate
	Source        string
	Profile       string
	DataVersion   string
	Message       string
}

// RoadRouteProvider supplies road-network distance, duration, and geometry for resolved movement legs.
// Implementations must return ctx.Err() on caller cancellation and must be safe for concurrent use.
type RoadRouteProvider interface {
	Route(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error)
}

// RoadDistanceEstimateRequest is the input to a fallback RoadDistanceEstimator.
type RoadDistanceEstimateRequest struct {
	Sequence               int
	From                   ResolvedLocation
	To                     ResolvedLocation
	StraightLineDistanceKm float64
}

// RoadDistanceEstimate is a deterministic road-distance estimate and provenance.
type RoadDistanceEstimate struct {
	DistanceKm float64
	Model      string
	Warning    string
}

// RoadDistanceEstimator estimates road distance when no road-network provider result is available.
type RoadDistanceEstimator interface {
	Estimate(req *RoadDistanceEstimateRequest) (*RoadDistanceEstimate, error)
}

// Default distance-decay circuity model constants fitted to the documented OSRM calibration set.
const (
	DefaultDistanceDecayCoefficient = 1.6173976178145946
	DefaultDistanceDecayExponent    = 0.9579701056959417
	DefaultCircuityFactor           = 1.3
)

// DistanceDecayRoadDistanceEstimator applies coefficient * straightLineKm^exponent.
// Estimate validates the fields and names its model from their current values.
type DistanceDecayRoadDistanceEstimator struct {
	Coefficient float64
	Exponent    float64
}

// DefaultDistanceDecayEstimator is the default road-distance estimator for new movement requests.
// NewMovementRequest copies its current value, so later changes do not affect existing requests and
// changing one request's estimator does not affect others. Set it before using the package
// concurrently.
var DefaultDistanceDecayEstimator = &DistanceDecayRoadDistanceEstimator{
	Coefficient: DefaultDistanceDecayCoefficient,
	Exponent:    DefaultDistanceDecayExponent,
}

// defaultRoadDistanceEstimator returns a copy of DefaultDistanceDecayEstimator, or nil when a caller
// has cleared it, which request validation then rejects.
func defaultRoadDistanceEstimator() RoadDistanceEstimator {
	if DefaultDistanceDecayEstimator == nil {
		return nil
	}
	e := *DefaultDistanceDecayEstimator
	return &e
}

// NewDistanceDecayRoadDistanceEstimator validates parameters and constructs an estimator.
func NewDistanceDecayRoadDistanceEstimator(coefficient, exponent float64) (*DistanceDecayRoadDistanceEstimator, error) {
	e := &DistanceDecayRoadDistanceEstimator{Coefficient: coefficient, Exponent: exponent}
	if err := e.validate(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *DistanceDecayRoadDistanceEstimator) validate() error {
	if math.IsNaN(e.Coefficient) || math.IsInf(e.Coefficient, 0) || e.Coefficient < 1.0 {
		return rangeErrorf("coefficient", "The coefficient must be finite and at least 1.")
	}
	if math.IsNaN(e.Exponent) || math.IsInf(e.Exponent, 0) || e.Exponent <= 0.0 || e.Exponent > 1.0 {
		return rangeErrorf("exponent", "The exponent must be finite, greater than 0 and no greater than 1.")
	}
	return nil
}

// Estimate computes the distance-decay circuity estimate for req.
func (e *DistanceDecayRoadDistanceEstimator) Estimate(req *RoadDistanceEstimateRequest) (*RoadDistanceEstimate, error) {
	if req == nil {
		return nil, argErrorf("estimate request cannot be nil")
	}
	if err := e.validate(); err != nil {
		return nil, err
	}
	d := req.StraightLineDistanceKm
	if math.IsNaN(d) || math.IsInf(d, 0) || d < 0.0 {
		return nil, rangeErrorf("StraightLineDistanceKm", "Straight-line distance must be finite and non-negative.")
	}
	modelled := 0.0
	if d != 0.0 {
		modelled = e.Coefficient * math.Pow(d, e.Exponent)
	}
	if d > modelled {
		modelled = d
	}
	return &RoadDistanceEstimate{
		DistanceKm: modelled,
		Model:      "distance-decay-" + formatMaxDecimals(e.Coefficient, 5) + "x^" + formatMaxDecimals(e.Exponent, 5),
		Warning:    "Estimated with a distance-decay circuity model because no road-network route was available.",
	}, nil
}

// CircuityRoadDistanceEstimator multiplies great-circle distance by a constant Factor.
// Estimate validates Factor and names its model from the current value.
type CircuityRoadDistanceEstimator struct {
	Factor float64
}

// DefaultCircuityEstimator is the shared default constant-circuity estimator (1.3x).
var DefaultCircuityEstimator = &CircuityRoadDistanceEstimator{
	Factor: DefaultCircuityFactor,
}

// NewCircuityRoadDistanceEstimator validates factor and constructs a CircuityRoadDistanceEstimator.
func NewCircuityRoadDistanceEstimator(factor float64) (*CircuityRoadDistanceEstimator, error) {
	e := &CircuityRoadDistanceEstimator{Factor: factor}
	if err := e.validate(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *CircuityRoadDistanceEstimator) validate() error {
	if math.IsNaN(e.Factor) || math.IsInf(e.Factor, 0) || e.Factor < 1.0 {
		return rangeErrorf("factor", "The road circuity factor must be finite and at least 1.")
	}
	return nil
}

// Estimate computes the constant-circuity estimate for req.
func (e *CircuityRoadDistanceEstimator) Estimate(req *RoadDistanceEstimateRequest) (*RoadDistanceEstimate, error) {
	if req == nil {
		return nil, argErrorf("estimate request cannot be nil")
	}
	if err := e.validate(); err != nil {
		return nil, err
	}
	d := req.StraightLineDistanceKm
	if math.IsNaN(d) || math.IsInf(d, 0) || d < 0.0 {
		return nil, rangeErrorf("StraightLineDistanceKm", "Straight-line distance must be finite and non-negative.")
	}
	return &RoadDistanceEstimate{
		DistanceKm: d * e.Factor,
		Model:      "circuity-" + formatMaxDecimals(e.Factor, 3),
		Warning:    "Estimated from great-circle distance because no road-network route was available.",
	}, nil
}
