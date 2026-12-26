package traderouter

import (
	"math"
	"strings"
)

func validateMovementRequest(req *MovementRequest) error {
	if len(req.Legs) == 0 {
		return argErrorf("A movement needs at least one leg.")
	}
	if req.Emissions == nil {
		return argErrorf("Movement emissions cannot be null.")
	}
	if req.RoadDistanceEstimator == nil {
		return argErrorf("Movement road-distance estimator cannot be null.")
	}
	if !req.RoadRoutingMode.IsValid() {
		return argErrorf("Movement road-routing mode is unknown.")
	}
	if !req.RoadDurationMode.IsValid() {
		return argErrorf("Movement road-duration mode is unknown.")
	}
	if !req.RailRoutingMode.IsValid() {
		return argErrorf("Movement rail-routing mode is unknown.")
	}
	if math.IsNaN(req.RailNetworkSnapKm) || math.IsInf(req.RailNetworkSnapKm, 0) || req.RailNetworkSnapKm < 0 {
		return rangeErrorf("RailNetworkSnapKm", "Rail network snap distance must be finite and non-negative.")
	}
	if !(req.CoordinateCodeToleranceKm >= 0.0) {
		return rangeErrorf("CoordinateCodeToleranceKm", "Coordinate and code tolerance must be non-negative.")
	}
	if err := req.Emissions.Validate(); err != nil {
		return err
	}
	if err := validatePositiveOptional(req.CargoTonnes, "CargoTonnes"); err != nil {
		return err
	}
	if err := validatePositiveOptional(req.CargoTeu, "CargoTeu"); err != nil {
		return err
	}
	if math.IsNaN(req.PortDwellHours) || math.IsInf(req.PortDwellHours, 0) || req.PortDwellHours < 0 {
		return rangeErrorf("PortDwellHours", "Port dwell must be finite and non-negative.")
	}
	if req.SeaOperationalAllowance != nil &&
		(math.IsNaN(*req.SeaOperationalAllowance) || math.IsInf(*req.SeaOperationalAllowance, 0) || *req.SeaOperationalAllowance < 0) {
		return rangeErrorf("SeaOperationalAllowance", "Sea operational allowance must be finite and non-negative.")
	}
	if math.IsNaN(req.TransshipmentConnectionHours) || math.IsInf(req.TransshipmentConnectionHours, 0) || req.TransshipmentConnectionHours < 0 {
		return rangeErrorf("TransshipmentConnectionHours", "Transshipment connection time must be finite and non-negative.")
	}
	if err := validateHours(req.RailOriginTerminalHours, "RailOriginTerminalHours", "Rail origin terminal time"); err != nil {
		return err
	}
	if err := validateHours(req.RailDestinationTerminalHours, "RailDestinationTerminalHours", "Rail destination terminal time"); err != nil {
		return err
	}
	if err := validateHours(req.RailInterchangeHours, "RailInterchangeHours", "Rail interchange time"); err != nil {
		return err
	}
	if err := validateHours(req.RailBorderCrossingHours, "RailBorderCrossingHours", "Rail border-crossing time"); err != nil {
		return err
	}
	if _, hasSea := req.SpeedsKmh[ModeSea]; hasSea {
		return argErrorf("Sea speed is taken from SeaOptions.SpeedKnots; remove the Sea entry from SpeedsKmh.")
	}
	for mode, speed := range req.SpeedsKmh {
		if !mode.IsValid() || mode == ModeSea {
			return argErrorf("SpeedsKmh contains unsupported mode '%s'.", mode)
		}
		if math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 {
			return rangeErrorf("SpeedsKmh", "Speed for %s must be finite and positive.", mode)
		}
	}
	if req.SeaOptions != nil {
		if err := req.SeaOptions.Validate(); err != nil {
			return err
		}
	}
	for i, leg := range req.Legs {
		if leg == nil {
			return argErrorf("Movement leg %d is null.", i+1)
		}
		if !leg.Mode.IsValid() {
			return argErrorf("Movement leg %d has an unknown transport mode.", i+1)
		}
		if !leg.Kind.IsValid() || !leg.FromKind.IsValid() || !leg.ToKind.IsValid() {
			return argErrorf("Movement leg %d has an unknown leg or waypoint kind.", i+1)
		}
		if !leg.AirService.IsValid() {
			return argErrorf("Movement leg %d has an unknown air cargo service.", i+1)
		}
	}
	if _, err := buildMovementTopology(req.Legs); err != nil {
		return err
	}
	for code, coord := range req.Coordinates {
		if strings.TrimSpace(code) == "" {
			return argErrorf("Movement coordinate keys cannot be blank.")
		}
		if err := coord.Validate(); err != nil {
			return err
		}
	}
	for code, fn := range req.AdditionalLocationFunctions {
		if strings.TrimSpace(code) == "" {
			return argErrorf("Additional location function keys cannot be blank.")
		}
		if fn & ^allLocationFunctions != 0 {
			return argErrorf("Additional location functions for %s contain unknown flags.", code)
		}
	}
	if err := validateRouteOverrides(req, req.RoadRouteOverrides, ModeRoad); err != nil {
		return err
	}
	if err := validateRouteOverrides(req, req.RailRouteOverrides, ModeRail); err != nil {
		return err
	}
	for seq, count := range req.RailInterchangeCounts {
		if seq < 1 || seq > len(req.Legs) || req.Legs[seq-1].Mode != ModeRail {
			return argErrorf("Rail interchange count sequence %d does not refer to a rail leg.", seq)
		}
		if count < 0 {
			return rangeErrorf("RailInterchangeCounts", "Rail interchange count for leg %d must be non-negative.", seq)
		}
	}
	return nil
}

func validateRouteOverrides(req *MovementRequest, overrides map[int]*SuppliedRoute, mode TransportMode) error {
	modeWire, _ := mode.WireString()
	prefix := mode.String() + " route override sequence"
	for seq, route := range overrides {
		if seq < 1 || seq > len(req.Legs) {
			return argErrorf("%s %d is outside the movement's leg range.", prefix, seq)
		}
		if req.Legs[seq-1].Mode != mode {
			return argErrorf("%s %d does not refer to a %s leg.", prefix, seq, modeWire)
		}
		if route == nil {
			return argErrorf("%s %d is null.", prefix, seq)
		}
		if math.IsNaN(route.DistanceKm) || math.IsInf(route.DistanceKm, 0) || route.DistanceKm < 0.0 {
			return rangeErrorf("request", "%s %d has an invalid distance.", prefix, seq)
		}
		if route.DurationHours != nil && (math.IsNaN(*route.DurationHours) || math.IsInf(*route.DurationHours, 0) || *route.DurationHours < 0.0) {
			return rangeErrorf("request", "%s %d has an invalid duration.", prefix, seq)
		}
		if route.DistanceKm > 0.0 && route.DurationHours != nil && *route.DurationHours <= 0.0 {
			return rangeErrorf("request", "%s %d has a non-positive duration for a non-zero distance.", prefix, seq)
		}
		if strings.TrimSpace(route.Source) == "" {
			return argErrorf("%s %d has a blank source.", prefix, seq)
		}
		if len(route.Geometry) == 1 {
			return argErrorf("%s %d geometry needs at least two positions.", prefix, seq)
		}
		for _, c := range route.Geometry {
			if err := c.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePositiveOptional(val *float64, name string) error {
	if val != nil && (math.IsNaN(*val) || math.IsInf(*val, 0) || *val <= 0) {
		return rangeErrorf(name, "Cargo amount must be finite and positive when supplied.")
	}
	return nil
}

func validateHours(val float64, name, description string) error {
	if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return rangeErrorf(name, "%s must be finite and non-negative.", description)
	}
	return nil
}

func validateWaypoint(
	seq int,
	endpoint string,
	kind WaypointKind,
	mode TransportMode,
	loc ResolvedLocation,
	additionalFunctions map[string]LocationFunctions,
) error {
	if !loc.HasFunctions {
		return nil
	}
	functions := loc.Functions
	if loc.Code != "" {
		if declared, ok := additionalFunctions[strings.ToUpper(loc.Code)]; ok {
			functions |= declared
		}
	}
	var reqByKind LocationFunctions
	switch kind {
	case WaypointUnspecified, WaypointPlace:
		reqByKind = FuncNone
	case WaypointPort:
		reqByKind = FuncSeaPort
	case WaypointAirport:
		reqByKind = FuncAirport
	case WaypointStation:
		reqByKind = FuncRailTerminal
	case WaypointTerminal:
		reqByKind = FuncSeaPort | FuncRailTerminal | FuncRoadTerminal | FuncMultimodal
	case WaypointDepot:
		reqByKind = FuncRoadTerminal | FuncRailTerminal | FuncMultimodal
	default:
		return rangeErrorf("waypointKind", "Unknown waypoint kind: %d", kind)
	}
	if reqByKind != FuncNone && functions&reqByKind == 0 {
		return argErrorf("Leg %d %s location %s is declared as %s, but UN/LOCODE records %s. %s",
			seq, endpoint, loc.Label(), kind, describeFunctions(functions), additionalFunctionsHint)
	}

	var reqByMode LocationFunctions
	switch mode {
	case ModeSea:
		reqByMode = FuncSeaPort
	case ModeAir:
		reqByMode = FuncAirport
	case ModeRail:
		reqByMode = FuncRailTerminal | FuncMultimodal
	case ModeRoad:
		reqByMode = FuncNone
	default:
		return rangeErrorf("mode", "Unknown transport mode: %d", mode)
	}
	if reqByMode != FuncNone && functions&reqByMode == 0 {
		wire, _ := mode.WireString()
		return argErrorf("Leg %d uses %s, but its %s location %s is recorded as %s rather than a compatible %s terminal. %s",
			seq, mode, endpoint, loc.Label(), describeFunctions(functions), wire, additionalFunctionsHint)
	}
	return nil
}
