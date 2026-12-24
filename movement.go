package traderouter

import (
	"fmt"
	"strings"
)

// TransportMode enumerates the supported transport modes for movement legs.
type TransportMode int

const (
	ModeSea TransportMode = iota
	ModeRoad
	ModeRail
	ModeAir
)

// IsValid reports whether m is a defined TransportMode.
func (m TransportMode) IsValid() bool {
	return m >= ModeSea && m <= ModeAir
}

// WireString returns the canonical lower-case identifier for GeoJSON output.
func (m TransportMode) WireString() (string, error) {
	switch m {
	case ModeSea:
		return "sea", nil
	case ModeRoad:
		return "road", nil
	case ModeRail:
		return "rail", nil
	case ModeAir:
		return "air", nil
	default:
		return "", rangeErrorf("mode", "unknown transport mode: %d", m)
	}
}

// String returns the display name ("Sea", "Road", "Rail", "Air").
func (m TransportMode) String() string {
	switch m {
	case ModeSea:
		return "Sea"
	case ModeRoad:
		return "Road"
	case ModeRail:
		return "Rail"
	case ModeAir:
		return "Air"
	default:
		return fmt.Sprintf("%d", m)
	}
}

// LegKind enumerates the role of a leg within a movement.
type LegKind int

const (
	LegMain LegKind = iota
	LegPickup
	LegDelivery
)

// IsValid reports whether k is a defined LegKind.
func (k LegKind) IsValid() bool {
	return k >= LegMain && k <= LegDelivery
}

// WireString returns the canonical lower-case identifier for GeoJSON output.
func (k LegKind) WireString() (string, error) {
	switch k {
	case LegMain:
		return "main", nil
	case LegPickup:
		return "pickup", nil
	case LegDelivery:
		return "delivery", nil
	default:
		return "", rangeErrorf("kind", "unknown leg kind: %d", k)
	}
}

// String returns the display name ("Main", "Pickup", "Delivery").
func (k LegKind) String() string {
	switch k {
	case LegMain:
		return "Main"
	case LegPickup:
		return "Pickup"
	case LegDelivery:
		return "Delivery"
	default:
		return fmt.Sprintf("%d", k)
	}
}

// WaypointKind declares the semantic transport role of a movement endpoint.
type WaypointKind int

const (
	WaypointUnspecified WaypointKind = iota
	WaypointPlace
	WaypointPort
	WaypointAirport
	WaypointStation
	WaypointTerminal
	WaypointDepot
)

// IsValid reports whether k is a defined WaypointKind.
func (k WaypointKind) IsValid() bool {
	return k >= WaypointUnspecified && k <= WaypointDepot
}

// String returns the display name for k.
func (k WaypointKind) String() string {
	switch k {
	case WaypointUnspecified:
		return "Unspecified"
	case WaypointPlace:
		return "Place"
	case WaypointPort:
		return "Port"
	case WaypointAirport:
		return "Airport"
	case WaypointStation:
		return "Station"
	case WaypointTerminal:
		return "Terminal"
	case WaypointDepot:
		return "Depot"
	default:
		return fmt.Sprintf("%d", k)
	}
}

var modeSpellings = []struct {
	mode      TransportMode
	spellings []string
}{
	{ModeSea, []string{"sea", "ocean", "vessel", "ship"}},
	{ModeRoad, []string{"road", "truck", "lorry"}},
	{ModeRail, []string{"rail", "train"}},
	{ModeAir, []string{"air", "flight", "plane"}},
}

var kindSpellings = []struct {
	kind      LegKind
	spellings []string
}{
	{LegMain, []string{"main"}},
	{LegPickup, []string{"pickup", "collection"}},
	{LegDelivery, []string{"delivery"}},
}

// TryParseMode parses a mode word or synonym case-insensitively.
func TryParseMode(text string) (TransportMode, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, false
	}
	for _, entry := range modeSpellings {
		for _, s := range entry.spellings {
			if strings.EqualFold(trimmed, s) {
				return entry.mode, true
			}
		}
	}
	return 0, false
}

// TryParseKind parses a leg kind word or synonym case-insensitively.
func TryParseKind(text string) (LegKind, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, false
	}
	for _, entry := range kindSpellings {
		for _, s := range entry.spellings {
			if strings.EqualFold(trimmed, s) {
				return entry.kind, true
			}
		}
	}
	return 0, false
}

// Location references a place by UN/LOCODE, coordinate, or both.
type Location struct {
	Code       string
	Coordinate *Coordinate
	Name       string
}

// LocationFromCode creates a Location from a code (upper-cased and trimmed).
func LocationFromCode(code string) (Location, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return Location{}, argErrorf("Location code cannot be null or whitespace.")
	}
	return Location{Code: strings.ToUpper(trimmed)}, nil
}

// LocationFromCodeAndCoord creates a Location from a code with an explicit coordinate and optional name.
func LocationFromCodeAndCoord(code string, coord Coordinate, name string) (Location, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return Location{}, argErrorf("Location code cannot be null or whitespace.")
	}
	return Location{
		Code:       strings.ToUpper(trimmed),
		Coordinate: &coord,
		Name:       name,
	}, nil
}

// LocationFromCoordinate creates a coordinate-only Location with an optional display name.
func LocationFromCoordinate(coord Coordinate, name string) Location {
	return Location{
		Coordinate: &coord,
		Name:       name,
	}
}

// clone returns a copy of l that does not share its Coordinate.
func (l Location) clone() Location {
	if l.Coordinate != nil {
		c := *l.Coordinate
		l.Coordinate = &c
	}
	return l
}

// String returns the best human-readable identifier for l.
func (l Location) String() string {
	if l.Code != "" {
		return l.Code
	}
	if l.Name != "" {
		return l.Name
	}
	if l.Coordinate != nil {
		return l.Coordinate.String()
	}
	return "?"
}

// ResolvedLocation is a location whose coordinate has been determined.
type ResolvedLocation struct {
	Code         string
	Name         string
	Coordinate   Coordinate
	Port         *Port
	Source       string
	HasFunctions bool
	Functions    LocationFunctions
}

// Label returns the best available label: code, then name, then coordinate string.
func (r ResolvedLocation) Label() string {
	if r.Code != "" {
		return r.Code
	}
	if r.Name != "" {
		return r.Name
	}
	return r.Coordinate.String()
}

// LocationResolver supplies coordinates for location codes absent from request overrides
// and the embedded port/UN/LOCODE databases.
type LocationResolver interface {
	TryResolve(code string) (coord Coordinate, name string, ok bool)
}

// SuppliedRoute holds an externally routed road or rail result imported by the caller.
type SuppliedRoute struct {
	DistanceKm    float64
	DurationHours *float64
	Geometry      []Coordinate
	Source        string
}

// MovementLeg describes one leg of a movement from From to To by Mode.
type MovementLeg struct {
	From       Location
	To         Location
	Mode       TransportMode
	Kind       LegKind
	FromKind   WaypointKind
	ToKind     WaypointKind
	AirService AirCargoService
	Run        *string
	StopKg     *float64
	StopTeu    *float64
}

// clone returns a copy of l that shares no mutable state with it.
func (l *MovementLeg) clone() *MovementLeg {
	c := *l
	c.From = l.From.clone()
	c.To = l.To.clone()
	if l.Run != nil {
		run := *l.Run
		c.Run = &run
	}
	c.StopKg = copyFloatPtr(l.StopKg)
	c.StopTeu = copyFloatPtr(l.StopTeu)
	return &c
}

// String formats a concise description of the leg.
func (l *MovementLeg) String() string {
	if l.Run != nil {
		return fmt.Sprintf("%s[%s] %s to %s %s", l.Kind, *l.Run, l.From, l.To, l.Mode)
	}
	return fmt.Sprintf("%s %s to %s %s", l.Kind, l.From, l.To, l.Mode)
}

// MovementRequest describes a multi-leg movement to route.
// Construct defaults with NewMovementRequest so explicit zero values remain distinguishable.
type MovementRequest struct {
	Legs                         []*MovementLeg
	Coordinates                  map[string]Coordinate
	CoordinateCodeToleranceKm    float64
	Resolver                     LocationResolver
	AdditionalLocationFunctions  map[string]LocationFunctions
	SeaOptions                   *Options
	Emissions                    *EmissionFactors
	CargoTonnes                  *float64
	CargoTeu                     *float64
	PortDwellHours               float64
	SeaOperationalAllowance      *float64
	TransshipmentConnectionHours float64
	RailOriginTerminalHours      float64
	RailDestinationTerminalHours float64
	RailInterchangeHours         float64
	RailInterchangeCounts        map[int]int
	RailBorderCrossingHours      float64
	SpeedsKmh                    map[TransportMode]float64
	RoadRouteProvider            RoadRouteProvider
	RailRoutingMode              RailRoutingMode
	RailNetworkSnapKm            float64
	RoadRoutingMode              RoadRoutingMode
	RoadDurationMode             RoadDurationMode
	RoadDistanceEstimator        RoadDistanceEstimator
	RoadRouteOverrides           map[int]*SuppliedRoute
	RailRouteOverrides           map[int]*SuppliedRoute
}

// NewMovementRequest returns a MovementRequest initialized with TradeRouter defaults.
func NewMovementRequest(legs ...*MovementLeg) *MovementRequest {
	return &MovementRequest{
		Legs:                         legs,
		Coordinates:                  make(map[string]Coordinate),
		CoordinateCodeToleranceKm:    50.0,
		AdditionalLocationFunctions:  make(map[string]LocationFunctions),
		Emissions:                    GlecDefaults(),
		PortDwellHours:               24.0,
		TransshipmentConnectionHours: 48.0,
		RailInterchangeCounts:        make(map[int]int),
		SpeedsKmh: map[TransportMode]float64{
			ModeRoad: 60.0,
			ModeRail: 80.0,
			ModeAir:  800.0,
		},
		RailRoutingMode:       RailRoutingPreferNetworkThenGreatCircle,
		RailNetworkSnapKm:     25.0,
		RoadRoutingMode:       RoadRoutingPreferNetworkThenEstimate,
		RoadDurationMode:      RoadDurationConfiguredSpeed,
		RoadDistanceEstimator: newDefaultDistanceDecayEstimator(),
		RoadRouteOverrides:    make(map[int]*SuppliedRoute),
		RailRouteOverrides:    make(map[int]*SuppliedRoute),
	}
}

// LegResult holds the routed result for one leg of a movement.
type LegResult struct {
	Sequence int
	Leg      *MovementLeg
	From     ResolvedLocation
	To       ResolvedLocation
	Feature  *Feature
	CargoKg  *float64
	CargoTeu *float64
}

// Length returns the leg length in the movement's units.
func (r *LegResult) Length() float64 { return r.Feature.Properties.Length }

// DurationHours returns the leg travelling duration in hours.
func (r *LegResult) DurationHours() float64 { return r.Feature.Properties.DurationHours }

// PortHours returns sea port dwell hours (0 for non-sea legs).
func (r *LegResult) PortHours() float64 {
	if r.Feature.Properties.PortHours == nil {
		return 0
	}
	return *r.Feature.Properties.PortHours
}

// OperationalAllowanceHours returns sea operational allowance hours (0 for non-sea legs).
func (r *LegResult) OperationalAllowanceHours() float64 {
	if r.Feature.Properties.OperationalAllowanceHours == nil {
		return 0
	}
	return *r.Feature.Properties.OperationalAllowanceHours
}

// ConnectionHours returns transshipment connection hours before this leg.
func (r *LegResult) ConnectionHours() float64 {
	if r.Feature.Properties.ConnectionHours == nil {
		return 0
	}
	return *r.Feature.Properties.ConnectionHours
}

// RailTerminalHours returns rail origin + destination terminal dwell hours (0 for non-rail legs).
func (r *LegResult) RailTerminalHours() float64 {
	if r.Feature.Properties.RailTerminalHours == nil {
		return 0
	}
	return *r.Feature.Properties.RailTerminalHours
}

// RailInterchangeHours returns rail Class I interchange hours (0 for non-rail legs).
func (r *LegResult) RailInterchangeHours() float64 {
	if r.Feature.Properties.RailInterchangeHours == nil {
		return 0
	}
	return *r.Feature.Properties.RailInterchangeHours
}

// BorderHours returns rail border-crossing hours (0 for non-rail legs).
func (r *LegResult) BorderHours() float64 {
	if r.Feature.Properties.BorderHours == nil {
		return 0
	}
	return *r.Feature.Properties.BorderHours
}

// TransitHours returns modelled minimum transit hours including all configured allowances.
func (r *LegResult) TransitHours() float64 {
	if r.Feature.Properties.TransitHours == nil {
		return r.Feature.Properties.DurationHours
	}
	return *r.Feature.Properties.TransitHours
}

// Co2eGramsPerTonneKm returns the CO2e intensity in g per tonne-km.
func (r *LegResult) Co2eGramsPerTonneKm() float64 {
	if r.Feature.Properties.Co2eGramsPerTonneKm == nil {
		return 0
	}
	return *r.Feature.Properties.Co2eGramsPerTonneKm
}

// Co2eKgPerTonne returns CO2e in kg per tonne of cargo.
func (r *LegResult) Co2eKgPerTonne() float64 {
	if r.Feature.Properties.Co2eKgPerTonne == nil {
		return 0
	}
	return *r.Feature.Properties.Co2eKgPerTonne
}

// Co2eGramsPerTeuKm returns CO2e intensity in g per TEU-km when applicable.
func (r *LegResult) Co2eGramsPerTeuKm() *float64 { return r.Feature.Properties.Co2eGramsPerTeuKm }

// Co2eKg returns absolute CO2e in kg when cargo weight or TEU count is known.
func (r *LegResult) Co2eKg() *float64 { return r.Feature.Properties.Co2eKg }

// Co2eBasis returns how Co2eKg was derived.
func (r *LegResult) Co2eBasis() string {
	if r.Feature.Properties.Co2eBasis == nil {
		return ""
	}
	return *r.Feature.Properties.Co2eBasis
}

// Run returns the run label for this leg, or nil for unnamed runs and main carriage.
func (r *LegResult) Run() *string { return r.Leg.Run }

// RunResult holds aggregate metrics for one pickup or delivery run.
type RunResult struct {
	Kind           LegKind
	Name           *string
	Legs           []*LegResult
	Length         float64
	TransitHours   float64
	Co2eKgPerTonne float64
	Co2eKg         *float64
}

func newRunResult(kind LegKind, name *string, legs []*LegResult) *RunResult {
	var length, transit, co2ePerT, co2eTotal float64
	anyAbs := false
	for _, l := range legs {
		length += l.Length()
		transit += l.TransitHours()
		co2ePerT += l.Co2eKgPerTonne()
		if l.Co2eKg() != nil {
			co2eTotal += *l.Co2eKg()
			anyAbs = true
		}
	}
	var co2ePtr *float64
	if anyAbs {
		co2ePtr = &co2eTotal
	}
	return &RunResult{
		Kind:           kind,
		Name:           name,
		Legs:           legs,
		Length:         length,
		TransitHours:   transit,
		Co2eKgPerTonne: co2ePerT,
		Co2eKg:         co2ePtr,
	}
}

// MovementResult holds the routed result and totals for a complete movement.
type MovementResult struct {
	Legs                           []*LegResult
	Units                          string
	TotalLength                    float64
	TotalDurationHours             float64
	TotalPortHours                 float64
	TotalOperationalAllowanceHours float64
	TotalConnectionHours           float64
	TotalRailTerminalHours         float64
	TotalRailInterchangeHours      float64
	TotalBorderHours               float64
	TotalTransitHours              float64
	CriticalPath                   []int
	Runs                           []*RunResult
	LengthByMode                   map[TransportMode]float64
	TotalCo2eKgPerTonne            float64
	CargoTonnes                    *float64
	CargoTeu                       *float64
	TotalCo2eKg                    *float64
}

func newMovementResult(
	legs []*LegResult,
	units string,
	cargoTonnes *float64,
	cargoTeu *float64,
	topology *movementTopology,
) *MovementResult {
	runs := make([]*RunResult, 0, len(topology.pickupRuns)+len(topology.deliveryRuns))
	for _, r := range topology.pickupRuns {
		rl := make([]*LegResult, len(r.legs))
		for i, idx := range r.legs {
			rl[i] = legs[idx]
		}
		runs = append(runs, newRunResult(r.kind, r.name, rl))
	}
	for _, r := range topology.deliveryRuns {
		rl := make([]*LegResult, len(r.legs))
		for i, idx := range r.legs {
			rl[i] = legs[idx]
		}
		runs = append(runs, newRunResult(r.kind, r.name, rl))
	}

	slowestPickupTime := slowestRun(runs, LegPickup, func(r *RunResult) float64 { return r.TransitHours })
	slowestDeliveryTime := slowestRun(runs, LegDelivery, func(r *RunResult) float64 { return r.TransitHours })
	critical := pathThrough(legs, slowestPickupTime, slowestDeliveryTime)
	criticalPath := make([]int, len(critical))
	for i, l := range critical {
		criticalPath[i] = l.Sequence
	}

	slowestPickupCo2 := slowestRun(runs, LegPickup, func(r *RunResult) float64 { return r.Co2eKgPerTonne })
	slowestDeliveryCo2 := slowestRun(runs, LegDelivery, func(r *RunResult) float64 { return r.Co2eKgPerTonne })
	var totalCo2PerTonne float64
	for _, l := range pathThrough(legs, slowestPickupCo2, slowestDeliveryCo2) {
		totalCo2PerTonne += l.Co2eKgPerTonne()
	}

	var totalLen, totalCo2Kg float64
	anyAbs := false
	byMode := make(map[TransportMode]float64, 4)
	for _, l := range legs {
		totalLen += l.Length()
		if l.Co2eKg() != nil {
			totalCo2Kg += *l.Co2eKg()
			anyAbs = true
		}
		byMode[l.Leg.Mode] += l.Length()
	}

	var totalHours, totalPort, totalOp, totalConn, totalRailTerm, totalRailInt, totalBorder, totalTransit float64
	for _, l := range critical {
		totalHours += l.DurationHours()
		totalPort += l.PortHours()
		totalOp += l.OperationalAllowanceHours()
		totalConn += l.ConnectionHours()
		totalRailTerm += l.RailTerminalHours()
		totalRailInt += l.RailInterchangeHours()
		totalBorder += l.BorderHours()
		totalTransit += l.TransitHours()
	}

	var totalCo2KgPtr *float64
	if anyAbs {
		totalCo2KgPtr = &totalCo2Kg
	}
	return &MovementResult{
		Legs:                           legs,
		Units:                          units,
		TotalLength:                    totalLen,
		TotalDurationHours:             totalHours,
		TotalPortHours:                 totalPort,
		TotalOperationalAllowanceHours: totalOp,
		TotalConnectionHours:           totalConn,
		TotalRailTerminalHours:         totalRailTerm,
		TotalRailInterchangeHours:      totalRailInt,
		TotalBorderHours:               totalBorder,
		TotalTransitHours:              totalTransit,
		CriticalPath:                   criticalPath,
		Runs:                           runs,
		LengthByMode:                   byMode,
		TotalCo2eKgPerTonne:            totalCo2PerTonne,
		CargoTonnes:                    cargoTonnes,
		CargoTeu:                       cargoTeu,
		TotalCo2eKg:                    totalCo2KgPtr,
	}
}

func pathThrough(legs []*LegResult, pickup, delivery *RunResult) []*LegResult {
	path := make([]*LegResult, 0, len(legs))
	if pickup != nil {
		path = append(path, pickup.Legs...)
	}
	for _, l := range legs {
		if l.Leg.Kind == LegMain {
			path = append(path, l)
		}
	}
	if delivery != nil {
		path = append(path, delivery.Legs...)
	}
	return path
}

func slowestRun(runs []*RunResult, kind LegKind, measure func(*RunResult) float64) *RunResult {
	var best *RunResult
	for _, r := range runs {
		if r.Kind == kind && (best == nil || measure(r) > measure(best)) {
			best = r
		}
	}
	return best
}

// ToFeatureCollection converts the movement result into a GeoJSON FeatureCollection.
func (m *MovementResult) ToFeatureCollection() FeatureCollection {
	features := make([]*Feature, len(m.Legs))
	for i, l := range m.Legs {
		features[i] = l.Feature
	}
	return FeatureCollection{
		Features: features,
		Properties: &MovementProperties{
			TotalLength:                    m.TotalLength,
			Units:                          m.Units,
			TotalDurationHours:             m.TotalDurationHours,
			TotalPortHours:                 m.TotalPortHours,
			TotalOperationalAllowanceHours: m.TotalOperationalAllowanceHours,
			TotalConnectionHours:           m.TotalConnectionHours,
			TotalRailTerminalHours:         m.TotalRailTerminalHours,
			TotalRailInterchangeHours:      m.TotalRailInterchangeHours,
			TotalBorderHours:               m.TotalBorderHours,
			TotalTransitHours:              m.TotalTransitHours,
			LegCount:                       len(m.Legs),
			TotalCo2eKgPerTonne:            m.TotalCo2eKgPerTonne,
			CargoTonnes:                    m.CargoTonnes,
			CargoTeu:                       m.CargoTeu,
			TotalCo2eKg:                    m.TotalCo2eKg,
		},
	}
}

// ToJSON serializes the movement as a GeoJSON FeatureCollection string.
func (m *MovementResult) ToJSON(indented bool) (string, error) {
	return m.ToFeatureCollection().ToJSON(indented)
}

// ToText formats the movement as a human-readable table matching TradeRouter.Net.
func (m *MovementResult) ToText(includeExplanations bool) string {
	return formatMovementText(m, includeExplanations)
}
