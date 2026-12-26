package traderouter

import (
	"context"
	"math"
	"strings"
)

func (e *RouterEngine) calculateSeaLeg(seq int, leg *MovementLeg, from, to ResolvedLocation, opts *Options) (*Feature, error) {
	routingOpts := opts
	if !opts.ReturnPassages {
		var err error
		routingOpts, err = opts.Clone()
		if err != nil {
			return nil, err
		}
		routingOpts.ReturnPassages = true
	}
	feature, err := e.CalculateRoute(from.Coordinate, to.Coordinate, routingOpts)
	if err != nil {
		return nil, err
	}
	if feature.Geometry == nil || len(feature.Geometry.Positions()) < 2 {
		return nil, opErrorf("Leg %d (%s) has no sea route between %s and %s under the current passage restrictions.",
			seq, leg.String(), from.Label(), to.Label())
	}
	if feature.Properties.PortOrigin == nil {
		feature.Properties.PortOrigin = from.Port.clone()
	}
	if feature.Properties.PortDest == nil {
		feature.Properties.PortDest = to.Port.clone()
	}
	feature.Properties.DistanceWarning = describeNetworkAccess(
		from.Label(), feature.Properties.originNetworkAccessKm,
		to.Label(), feature.Properties.destNetworkAccessKm,
		routingOpts.NetworkAccessWarningKm,
		feature.Properties.networkAccessSingleNode, true,
	)
	return feature, nil
}

func describeNetworkAccess(
	originLabel string, originKm float64,
	destLabel string, destKm float64,
	limitKm float64, singleNode, joinedInLength bool,
) *string {
	var ends []string
	if originKm > limitKm {
		label := originLabel
		if label == "" {
			label = "The origin"
		}
		ends = append(ends, label+" is "+formatNumberCommas(originKm, 0)+" km")
	}
	if destKm > limitKm {
		label := destLabel
		if label == "" {
			if len(ends) == 0 {
				label = "The destination"
			} else {
				label = "the destination"
			}
		}
		ends = append(ends, label+" is "+formatNumberCommas(destKm, 0)+" km")
	}
	if len(ends) == 0 {
		return nil
	}
	var connector string
	switch {
	case singleNode:
		connector = "Both ends snap to the same node, so the route is a straight line between them, which may cross land and is not a sailed track."
	case joinedInLength:
		connector = "The route joins the network there in a straight line, counted in the length, which may cross land and is not a sailed track."
	default:
		connector = "The route does not run to the requested point, so its length leaves part or all of the gap out."
	}
	msg := strings.Join(ends, " and ") +
		" from the nearest node of the maritime network, beyond the " +
		formatNumberCommas(limitKm, 0) + " km NetworkAccessWarningKm. " + connector
	return &msg
}

func calculateStraightLeg(
	from, to ResolvedLocation,
	mode TransportMode,
	units DistanceUnit,
	speedsKmh map[TransportMode]float64,
) (*Feature, error) {
	speedKmh, ok := speedsKmh[mode]
	if !ok || speedKmh <= 0 {
		return nil, argErrorf("No positive speed configured for mode %s. Set MovementRequest.SpeedsKmh[%s].", mode, mode)
	}
	coords := NormalizeRoute([]Coordinate{from.Coordinate, to.Coordinate})
	length, err := CalculatePathLength(coords, units)
	if err != nil {
		return nil, err
	}
	kmCoef, _ := UnitKm.SpeedCoefficient()
	speedKnots := speedKmh / kmCoef
	dur, err := CalculateDurationHours(speedKnots, length, units)
	if err != nil {
		return nil, err
	}
	geom, err := GeometryFromCoordinates(coords)
	if err != nil {
		return nil, err
	}
	unitStr, _ := units.UnitString()
	return &Feature{
		Geometry: geom,
		Properties: RouteProperties{
			Length:         length,
			Units:          unitStr,
			DurationHours:  dur,
			DistanceBasis:  ptr("great_circle"),
			DistanceSource: ptr("built_in"),
			DurationBasis:  ptr("assumed_speed"),
			GeometryBasis:  ptr("great_circle"),
			PortOrigin:     from.Port.clone(),
			PortDest:       to.Port.clone(),
		},
	}, nil
}

func (e *RouterEngine) calculateRailLeg(
	from, to ResolvedLocation,
	units DistanceUnit,
	req *MovementRequest,
) (*Feature, bool, float64, float64, error) {
	if req.RailRoutingMode == RailRoutingGreatCircleOnly || distanceKmUnchecked(from.Coordinate, to.Coordinate) <= samePlaceKm {
		f, err := calculateStraightLeg(from, to, ModeRail, units, req.SpeedsKmh)
		return f, false, 0, 0, err
	}
	graph, err := e.RailGraph()
	if err != nil {
		return nil, false, 0, 0, err
	}
	originID, err := graph.FindNearestNode(from.Coordinate)
	if err != nil {
		return nil, false, 0, 0, err
	}
	destID, err := graph.FindNearestNode(to.Coordinate)
	if err != nil {
		return nil, false, 0, 0, err
	}
	accessKm := distanceKmUnchecked(from.Coordinate, graph.nodeCoords[originID])
	egressKm := distanceKmUnchecked(graph.nodeCoords[destID], to.Coordinate)

	var reason string
	if (accessKm > req.RailNetworkSnapKm && isListedOutsideRailCountries(from)) ||
		(egressKm > req.RailNetworkSnapKm && isListedOutsideRailCountries(to)) {
		reason = from.Label() + " to " + to.Label() +
			" is outside the United States, Canada and Mexico, the only countries the embedded rail network covers."
	} else if accessKm > req.RailNetworkSnapKm || egressKm > req.RailNetworkSnapKm {
		label, gapKm := from.Label(), accessKm
		if egressKm > accessKm {
			label, gapKm = to.Label(), egressKm
		}
		reason = label + " is " + formatNumberCommas(gapKm, 0) +
			" km from the nearest main line of the embedded North American rail network, beyond the " +
			formatNumberCommas(req.RailNetworkSnapKm, 0) + " km limit."
	} else {
		networkKm, path, err := BidirectionalDijkstraFindPath(graph, originID, destID, nil)
		if err != nil {
			return nil, true, accessKm, egressKm, err
		}
		if len(path) > 0 && !math.IsInf(networkKm, 0) {
			f, err := createRailNetworkFeature(graph, from, to, units, req.SpeedsKmh, accessKm+networkKm+egressKm, path)
			return f, true, accessKm, egressKm, err
		}
		reason = "No connected main line joins " + from.Label() + " and " + to.Label() + " on the embedded North American rail network."
	}

	feature, err := calculateStraightLeg(from, to, ModeRail, units, req.SpeedsKmh)
	if err != nil {
		return nil, true, accessKm, egressKm, err
	}
	warning := reason +
		" Great-circle distance used: a straight-line lower bound, shorter than the shortest feasible rail distance that ISO 14083 and GLEC call for." +
		" Supply the distance in MovementRequest.RailRouteOverrides where it is known."
	feature.Properties.DistanceWarning = &warning
	feature.Properties.distanceFallback = true
	return feature, true, accessKm, egressKm, nil
}

func isListedOutsideRailCountries(loc ResolvedLocation) bool {
	if !loc.HasFunctions {
		return false
	}
	c := countryOfLocation(loc)
	return c != "" && c != "US" && c != "CA" && c != "MX"
}

func (e *RouterEngine) isNorthAmericanRail(from, to ResolvedLocation, req *MovementRequest) (bool, error) {
	graph, err := e.RailGraph()
	if err != nil {
		return false, err
	}
	oID, err := graph.FindNearestNode(from.Coordinate)
	if err != nil {
		return false, err
	}
	dID, err := graph.FindNearestNode(to.Coordinate)
	if err != nil {
		return false, err
	}
	return distanceKmUnchecked(from.Coordinate, graph.nodeCoords[oID]) <= req.RailNetworkSnapKm &&
		distanceKmUnchecked(to.Coordinate, graph.nodeCoords[dID]) <= req.RailNetworkSnapKm, nil
}

func createRailNetworkFeature(
	graph *MaritimeGraph,
	from, to ResolvedLocation,
	units DistanceUnit,
	speedsKmh map[TransportMode]float64,
	distanceKm float64,
	path []Coordinate,
) (*Feature, error) {
	speedKmh, ok := speedsKmh[ModeRail]
	if !ok || speedKmh <= 0 {
		return nil, argErrorf("No positive speed configured for mode Rail. Set MovementRequest.SpeedsKmh[ModeRail].")
	}

	railroads := []string{}
	seenRR := make(map[string]struct{}, 8)
	segments := make([]RailSegment, 0, len(path))
	for i := 1; i < len(path); i++ {
		owner := graph.GetPassageByCoord(path[i-1], path[i])
		segments = append(segments, RailSegment{Owner: owner, Km: distanceKmUnchecked(path[i-1], path[i])})
		if owner != "" {
			if _, exists := seenRR[owner]; !exists {
				seenRR[owner] = struct{}{}
				railroads = append(railroads, owner)
			}
		}
	}

	coords := make([]Coordinate, 0, len(path)+2)
	var err error
	coords, err = addIfDifferent(coords, from.Coordinate)
	if err != nil {
		return nil, err
	}
	for _, c := range path {
		coords, err = addIfDifferent(coords, c)
		if err != nil {
			return nil, err
		}
	}
	coords, err = addIfDifferent(coords, to.Coordinate)
	if err != nil {
		return nil, err
	}
	if len(coords) == 1 {
		coords = append(coords, to.Coordinate)
	}

	factor, err := units.ConversionFactorFromMeters()
	if err != nil {
		return nil, err
	}
	unitStr, _ := units.UnitString()
	geom, err := GeometryFromCoordinates(NormalizeRoute(coords))
	if err != nil {
		return nil, err
	}
	interchanges := CountClassIInterchanges(segments)
	return &Feature{
		Geometry: geom,
		Properties: RouteProperties{
			Length:             distanceKm * 1000.0 * factor,
			Units:              unitStr,
			DurationHours:      distanceKm / speedKmh,
			DistanceBasis:      ptr("rail_network"),
			StraightLineLength: ptr(distanceKmUnchecked(from.Coordinate, to.Coordinate) * 1000.0 * factor),
			DistanceSource:     ptr("narn"),
			DurationBasis:      ptr("assumed_speed"),
			GeometryBasis:      ptr("rail_network"),
			Railroads:          &railroads,
			RailInterchanges:   &interchanges,
			PortOrigin:         from.Port.clone(),
			PortDest:           to.Port.clone(),
		},
	}, nil
}

func createSuppliedRailLeg(
	from, to ResolvedLocation,
	units DistanceUnit,
	speedsKmh map[TransportMode]float64,
	route *SuppliedRoute,
) (*Feature, error) {
	var durationHours float64
	durationBasis := "supplied"
	if route.DurationHours != nil {
		durationHours = *route.DurationHours
	} else {
		speedKmh, ok := speedsKmh[ModeRail]
		if !ok || speedKmh <= 0 {
			return nil, argErrorf("No positive speed configured for mode Rail. Set MovementRequest.SpeedsKmh[ModeRail].")
		}
		durationHours = route.DistanceKm / speedKmh
		durationBasis = "assumed_speed"
	}
	factor, err := units.ConversionFactorFromMeters()
	if err != nil {
		return nil, err
	}
	unitStr, _ := units.UnitString()
	coords, err := buildContinuousGeometry(from.Coordinate, to.Coordinate, route.Geometry)
	if err != nil {
		return nil, err
	}
	geom, err := GeometryFromCoordinates(NormalizeRoute(coords))
	if err != nil {
		return nil, err
	}
	geomBasis := "great_circle"
	if len(route.Geometry) >= 2 {
		geomBasis = "supplied"
	}
	return &Feature{
		Geometry: geom,
		Properties: RouteProperties{
			Length:             route.DistanceKm * 1000.0 * factor,
			Units:              unitStr,
			DurationHours:      durationHours,
			DistanceBasis:      ptr("supplied"),
			StraightLineLength: ptr(distanceKmUnchecked(from.Coordinate, to.Coordinate) * 1000.0 * factor),
			DistanceSource:     ptr(route.Source),
			DurationBasis:      ptr(durationBasis),
			GeometryBasis:      ptr(geomBasis),
			PortOrigin:         from.Port.clone(),
			PortDest:           to.Port.clone(),
		},
	}, nil
}

func calculateRoadLeg(
	ctx context.Context,
	seq int,
	from, to ResolvedLocation,
	units DistanceUnit,
	req *MovementRequest,
	allowProvider bool,
) (*Feature, error) {
	straightLineKm := distanceKmUnchecked(from.Coordinate, to.Coordinate)

	if supplied, ok := req.RoadRouteOverrides[seq]; ok {
		return createRoadLegFeature(
			from, to, units, req.SpeedsKmh, req.RoadDurationMode,
			supplied.DistanceKm, supplied.DurationHours, supplied.Geometry,
			"supplied", supplied.Source, "", "", "", straightLineKm,
		)
	}

	if straightLineKm <= samePlaceKm {
		return createRoadLegFeature(
			from, to, units, req.SpeedsKmh, req.RoadDurationMode,
			0.0, nil, nil,
			"great_circle", "built_in", "", "", "", 0.0,
		)
	}

	if req.RoadRoutingMode == RoadRoutingRequireNetwork && req.RoadRouteProvider == nil {
		return nil, opErrorf("Road leg %d (%s to %s) requires a road-network provider, but none is configured.",
			seq, from.Label(), to.Label())
	}

	if allowProvider && req.RoadRouteProvider != nil && req.RoadRoutingMode != RoadRoutingEstimateOnly {
		res, err := req.RoadRouteProvider.Route(ctx, RoadRouteRequest{Sequence: seq, From: from, To: to})
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, opErrorf("Road-route provider returned null for leg %d.", seq)
		}
		if strings.TrimSpace(res.Source) == "" {
			return nil, opErrorf("Road-route provider returned a blank source for leg %d.", seq)
		}
		switch res.Status {
		case RoadRouteSuccess:
			if err := validateProviderSuccess(seq, res); err != nil {
				return nil, err
			}
			return createRoadLegFeature(
				from, to, units, req.SpeedsKmh, req.RoadDurationMode,
				*res.DistanceKm, res.DurationHours, res.Geometry,
				"road_network", res.Source, res.Profile, res.DataVersion, "", straightLineKm,
			)
		case RoadRouteNoRoute:
			msg := res.Message
			if msg == "" {
				msg = "no reason supplied"
			}
			return nil, opErrorf("Road leg %d (%s to %s) has no route according to %s: %s",
				seq, from.Label(), to.Label(), res.Source, msg)
		case RoadRouteOutsideCoverage, RoadRouteUnavailable:
			if req.RoadRoutingMode == RoadRoutingRequireNetwork {
				msg := res.Message
				if msg == "" {
					msg = res.Status.String()
				}
				return nil, opErrorf("Road leg %d (%s to %s) could not be routed by %s: %s",
					seq, from.Label(), to.Label(), res.Source, msg)
			}
			return estimateRoadLeg(seq, from, to, units, req, straightLineKm,
				res.Source+" returned "+res.Status.String()+": "+formatProviderReason(res.Message))
		default:
			return nil, opErrorf("Road-route provider returned unknown status '%d'.", res.Status)
		}
	}

	return estimateRoadLeg(seq, from, to, units, req, straightLineKm, "")
}

func formatProviderReason(message string) string {
	reason := strings.TrimSpace(message)
	if reason == "" {
		reason = "no reason supplied"
	}
	last := reason[len(reason)-1]
	if last == '.' || last == '!' || last == '?' {
		return reason
	}
	return reason + "."
}

func estimateRoadLeg(
	seq int,
	from, to ResolvedLocation,
	units DistanceUnit,
	req *MovementRequest,
	straightLineKm float64,
	providerWarning string,
) (*Feature, error) {
	est, err := req.RoadDistanceEstimator.Estimate(&RoadDistanceEstimateRequest{
		Sequence:               seq,
		From:                   from,
		To:                     to,
		StraightLineDistanceKm: straightLineKm,
	})
	if err != nil {
		return nil, err
	}
	if est == nil {
		return nil, opErrorf("Road-distance estimator returned null for leg %d.", seq)
	}
	if strings.TrimSpace(est.Model) == "" {
		return nil, opErrorf("Road-distance estimator returned a blank model for leg %d.", seq)
	}
	if strings.TrimSpace(est.Warning) == "" {
		return nil, opErrorf("Road-distance estimator returned a blank warning for leg %d.", seq)
	}
	if math.IsNaN(est.DistanceKm) || math.IsInf(est.DistanceKm, 0) || est.DistanceKm < straightLineKm {
		return nil, opErrorf("Road-distance estimator '%s' returned %v km for a %v km great-circle lower bound.",
			est.Model, est.DistanceKm, straightLineKm)
	}
	fellBack := strings.TrimSpace(providerWarning) != ""
	warning := est.Warning
	if fellBack {
		warning = providerWarning + " " + est.Warning
	}
	feature, err := createRoadLegFeature(
		from, to, units, req.SpeedsKmh, req.RoadDurationMode,
		est.DistanceKm, nil, nil,
		"circuity_estimate", est.Model, "", "", warning, straightLineKm,
	)
	if err != nil {
		return nil, err
	}
	feature.Properties.distanceFallback = fellBack
	return feature, nil
}

func createRoadLegFeature(
	from, to ResolvedLocation,
	units DistanceUnit,
	speedsKmh map[TransportMode]float64,
	roadDurationMode RoadDurationMode,
	distanceKm float64,
	durationHours *float64,
	geometry []Coordinate,
	distanceBasis, distanceSource, profile, dataVersion, warning string,
	straightLineKm float64,
) (*Feature, error) {
	if math.IsNaN(distanceKm) || math.IsInf(distanceKm, 0) || distanceKm < 0.0 {
		return nil, rangeErrorf("distanceKm", "Road distance must be finite and non-negative.")
	}
	if durationHours != nil && (math.IsNaN(*durationHours) || math.IsInf(*durationHours, 0) || *durationHours < 0.0) {
		return nil, rangeErrorf("durationHours", "Road duration must be finite and non-negative.")
	}
	if strings.TrimSpace(distanceSource) == "" {
		return nil, argErrorf("Road distance source cannot be blank.")
	}
	coords, err := buildContinuousGeometry(from.Coordinate, to.Coordinate, geometry)
	if err != nil {
		return nil, err
	}
	factor, err := units.ConversionFactorFromMeters()
	if err != nil {
		return nil, err
	}
	unitStr, _ := units.UnitString()

	useRouteDuration := roadDurationMode == RoadDurationRouteDurationWhenAvailable && durationHours != nil
	var resolvedDur float64
	if useRouteDuration {
		resolvedDur = *durationHours
	} else if distanceKm == 0.0 {
		resolvedDur = 0.0
	} else {
		speedKmh, ok := speedsKmh[ModeRoad]
		if !ok || speedKmh <= 0.0 {
			return nil, argErrorf("No positive speed configured for mode Road. Set MovementRequest.SpeedsKmh[ModeRoad].")
		}
		resolvedDur = distanceKm / speedKmh
	}

	durBasis := "assumed_speed"
	if useRouteDuration {
		if distanceBasis == "supplied" {
			durBasis = "supplied"
		} else {
			durBasis = "provider"
		}
	}
	geomBasis := "great_circle"
	if len(geometry) >= 2 {
		if distanceBasis == "supplied" {
			geomBasis = "supplied"
		} else {
			geomBasis = "road_network"
		}
	}

	geom, err := GeometryFromCoordinates(NormalizeRoute(coords))
	if err != nil {
		return nil, err
	}
	props := RouteProperties{
		Length:             distanceKm * 1000.0 * factor,
		Units:              unitStr,
		DurationHours:      resolvedDur,
		DistanceBasis:      ptr(distanceBasis),
		StraightLineLength: ptr(straightLineKm * 1000.0 * factor),
		DistanceSource:     ptr(distanceSource),
		DurationBasis:      ptr(durBasis),
		GeometryBasis:      ptr(geomBasis),
		PortOrigin:         from.Port.clone(),
		PortDest:           to.Port.clone(),
	}
	if profile != "" {
		props.RoutingProfile = ptr(profile)
	}
	if dataVersion != "" {
		props.RoutingDataVersion = ptr(dataVersion)
	}
	if warning != "" {
		props.DistanceWarning = ptr(warning)
	}
	return &Feature{Geometry: geom, Properties: props}, nil
}

func buildContinuousGeometry(from, to Coordinate, routed []Coordinate) ([]Coordinate, error) {
	coords := make([]Coordinate, 0, len(routed)+2)
	var err error
	coords, err = addIfDifferent(coords, from)
	if err != nil {
		return nil, err
	}
	if len(routed) >= 2 {
		for _, c := range routed {
			coords, err = addIfDifferent(coords, c)
			if err != nil {
				return nil, err
			}
		}
	}
	coords, err = addIfDifferent(coords, to)
	if err != nil {
		return nil, err
	}
	if len(coords) == 1 {
		coords = append(coords, to)
	}
	return coords, nil
}

func addIfDifferent(coords []Coordinate, c Coordinate) ([]Coordinate, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if len(coords) == 0 || coords[len(coords)-1] != c {
		coords = append(coords, c)
	}
	return coords, nil
}

func validateProviderSuccess(seq int, res *RoadRouteResult) error {
	if res.DistanceKm == nil || math.IsNaN(*res.DistanceKm) || math.IsInf(*res.DistanceKm, 0) || *res.DistanceKm < 0.0 {
		return opErrorf("Road-route provider returned an invalid distance for leg %d.", seq)
	}
	if res.DurationHours != nil && (math.IsNaN(*res.DurationHours) || math.IsInf(*res.DurationHours, 0) || *res.DurationHours < 0.0) {
		return opErrorf("Road-route provider returned an invalid duration for leg %d.", seq)
	}
	if *res.DistanceKm > 0.0 && res.DurationHours != nil && *res.DurationHours <= 0.0 {
		return opErrorf("Road-route provider returned a non-positive duration for non-zero leg %d.", seq)
	}
	if len(res.Geometry) == 1 {
		return opErrorf("Road-route provider returned fewer than two geometry positions for leg %d.", seq)
	}
	return nil
}
