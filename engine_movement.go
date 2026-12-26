package traderouter

import (
	"context"
	"slices"
	"strings"
)

// CalculateMovement routes a multi-leg movement synchronously.
// Returns ErrInvalidOperation if a configured RoadRouteProvider would be invoked.
func (e *RouterEngine) CalculateMovement(req *MovementRequest) (*MovementResult, error) {
	if req == nil {
		return nil, argErrorf("movement request cannot be nil")
	}
	req = withTrimmedCodes(req)
	if err := validateMovementRequest(req); err != nil {
		return nil, err
	}
	hasRoadWithoutOverride := false
	for i, leg := range req.Legs {
		if leg.Mode == ModeRoad {
			if _, overridden := req.RoadRouteOverrides[i+1]; !overridden {
				hasRoadWithoutOverride = true
				break
			}
		}
	}
	if req.RoadRouteProvider != nil && req.RoadRoutingMode != RoadRoutingEstimateOnly && hasRoadWithoutOverride {
		return nil, opErrorf(
			"This movement is configured to call a road-route provider. Use CalculateMovementContext so provider I/O does not block synchronously.")
	}
	return e.calculateMovementCore(context.Background(), req, false)
}

// CalculateMovementContext routes a multi-leg movement with context support, allowing a configured RoadRouteProvider to run.
func (e *RouterEngine) CalculateMovementContext(ctx context.Context, req *MovementRequest) (*MovementResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req == nil {
		return nil, argErrorf("movement request cannot be nil")
	}
	req = withTrimmedCodes(req)
	if err := validateMovementRequest(req); err != nil {
		return nil, err
	}
	return e.calculateMovementCore(ctx, req, true)
}

// withTrimmedCodes returns req with surrounding whitespace removed from every location code, so
// struct literals match overrides and lookups. Case is kept because lookups already ignore it and a
// caller's LocationResolver may not. A whitespace-only code is kept so that it is still rejected.
// The caller's request and legs are not modified; req itself is returned when nothing changes.
func withTrimmedCodes(req *MovementRequest) *MovementRequest {
	trimmed := req
	for i, leg := range req.Legs {
		if leg == nil {
			continue
		}
		from, to := trimCode(leg.From.Code), trimCode(leg.To.Code)
		if from == leg.From.Code && to == leg.To.Code {
			continue
		}
		if trimmed == req {
			c := *req
			c.Legs = slices.Clone(req.Legs)
			trimmed = &c
		}
		l := leg.clone()
		l.From.Code, l.To.Code = from, to
		trimmed.Legs[i] = l
	}
	return trimmed
}

func trimCode(code string) string {
	if t := strings.TrimSpace(code); t != "" {
		return t
	}
	return code
}

func (e *RouterEngine) calculateMovementCore(
	ctx context.Context,
	req *MovementRequest,
	allowProvider bool,
) (*MovementResult, error) {
	seaOptions, err := req.SeaOptions.Clone()
	if err != nil {
		return nil, err
	}
	seaOptions.AppendOriginDestination = true
	units := seaOptions.Units
	unitStr, err := units.UnitString()
	if err != nil {
		return nil, err
	}

	coordOverrides := make(map[string]Coordinate, len(req.Coordinates))
	for k, v := range req.Coordinates {
		coordOverrides[strings.ToUpper(strings.TrimSpace(k))] = v
	}
	addFuncs := make(map[string]LocationFunctions, len(req.AdditionalLocationFunctions))
	for k, v := range req.AdditionalLocationFunctions {
		addFuncs[strings.ToUpper(strings.TrimSpace(k))] = v
	}

	resolvedByCode := make(map[resolveCacheKey]resolvedEntry, len(req.Legs)*2)
	seaPortCodes := codesUsedOnlyAsSeaPorts(req)
	topology, err := buildMovementTopology(req.Legs)
	if err != nil {
		return nil, err
	}
	legCargoSlice, err := resolveMovementCargo(req, topology)
	if err != nil {
		return nil, err
	}
	isChain := len(topology.pickupRuns) <= 1 && len(topology.deliveryRuns) <= 1

	if !isChain {
		if err := e.checkRunsJoin(req, topology, resolvedByCode, seaPortCodes, coordOverrides, addFuncs); err != nil {
			return nil, err
		}
	}

	legResults := make([]*LegResult, 0, len(req.Legs))
	for i, leg := range req.Legs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		seq := i + 1
		fromEntry, err := e.resolveLocation(leg.From, req, resolvedByCode, seaPortCodes, coordOverrides, addFuncs)
		if err != nil {
			return nil, err
		}
		toEntry, err := e.resolveLocation(leg.To, req, resolvedByCode, seaPortCodes, coordOverrides, addFuncs)
		if err != nil {
			return nil, err
		}
		from, fromWarning := fromEntry.loc, fromEntry.warning
		to, toWarning := toEntry.loc, toEntry.warning

		if err := validateWaypoint(seq, "from", leg.FromKind, leg.Mode, from, addFuncs); err != nil {
			return nil, err
		}
		if err := validateWaypoint(seq, "to", leg.ToKind, leg.Mode, to, addFuncs); err != nil {
			return nil, err
		}
		for _, p := range topology.predecessors[i] {
			if err := checkLegJoin(topology, isChain, p, legResults[p].To, i, from); err != nil {
				return nil, err
			}
		}

		var (
			feature       *Feature
			railSnapKnown bool
			railAccessKm  float64
			railEgressKm  float64
		)
		switch leg.Mode {
		case ModeSea:
			feature, err = e.calculateSeaLeg(seq, leg, from, to, seaOptions)
			if err != nil {
				return nil, err
			}
			feature.Properties.DistanceBasis = ptr("maritime_network")
			feature.Properties.DistanceSource = ptr(e.maritimeDistanceSource)
			feature.Properties.GeometryBasis = ptr("maritime_network")
			feature.Properties.DurationBasis = ptr("assumed_speed")
		case ModeRoad:
			feature, err = calculateRoadLeg(ctx, seq, from, to, units, req, allowProvider)
			if err != nil {
				return nil, err
			}
		case ModeRail:
			if railRoute, ok := req.RailRouteOverrides[seq]; ok {
				feature, err = createSuppliedRailLeg(from, to, units, req.SpeedsKmh, railRoute)
			} else {
				feature, railSnapKnown, railAccessKm, railEgressKm, err = e.calculateRailLeg(from, to, units, req)
			}
			if err != nil {
				return nil, err
			}
		default:
			feature, err = calculateStraightLeg(from, to, leg.Mode, units, req.SpeedsKmh)
			if err != nil {
				return nil, err
			}
		}

		modeWire, _ := leg.Mode.WireString()
		kindWire, _ := leg.Kind.WireString()
		feature.Properties.Leg = ptr(seq)
		feature.Properties.Mode = ptr(modeWire)
		feature.Properties.Kind = ptr(kindWire)
		feature.Properties.From = ptr(from.Label())
		feature.Properties.To = ptr(to.Label())

		locWarn := fromWarning
		if fromWarning != toWarning {
			locWarn = joinWarnings(fromWarning, toWarning)
		}
		if locWarn != "" {
			feature.Properties.LocationWarning = ptr(locWarn)
		}

		isSea := leg.Mode == ModeSea
		followsSeaLeg := false
		if isSea {
			for _, p := range topology.predecessors[i] {
				if req.Legs[p].Mode == ModeSea {
					followsSeaLeg = true
					break
				}
			}
		}
		portHours := 0.0
		if isSea {
			portHours = 2.0 * req.PortDwellHours
		}
		feature.Properties.PortHours = ptr(portHours)

		if isSea {
			var passages []string
			if feature.Properties.TraversedPassages != nil {
				passages = *feature.Properties.TraversedPassages
			}
			var corridor string
			var fraction float64
			if req.SeaOperationalAllowance != nil {
				corridor = SeaAllowanceOverrideLabel
				fraction = *req.SeaOperationalAllowance
			} else {
				corridor, fraction = ResolveSeaServiceAllowance(passages, from.Coordinate, to.Coordinate)
			}
			feature.Properties.OperationalAllowanceFraction = ptr(fraction)
			feature.Properties.OperationalAllowanceCorridor = ptr(corridor)
			feature.Properties.OperationalAllowanceHours = ptr(feature.Properties.DurationHours * fraction)
			if !seaOptions.ReturnPassages {
				feature.Properties.TraversedPassages = nil
			}
		} else {
			feature.Properties.OperationalAllowanceHours = ptr(0.0)
		}

		connHours := 0.0
		if followsSeaLeg {
			connHours = req.TransshipmentConnectionHours
		}
		feature.Properties.ConnectionHours = ptr(connHours)

		railAllowanceHours := 0.0
		if leg.Mode == ModeRail {
			crossings := CountBorderCrossings(countryOfLocation(from), countryOfLocation(to))
			if interchanges, ok := req.RailInterchangeCounts[seq]; ok {
				feature.Properties.RailInterchanges = ptr(interchanges)
			}
			termHours := req.RailOriginTerminalHours + req.RailDestinationTerminalHours
			intCount := 0
			if feature.Properties.RailInterchanges != nil {
				intCount = *feature.Properties.RailInterchanges
			}
			intHours := float64(intCount) * req.RailInterchangeHours
			borderHours := float64(crossings) * req.RailBorderCrossingHours

			feature.Properties.RailTerminalHours = ptr(termHours)
			feature.Properties.RailInterchangeHours = ptr(intHours)
			feature.Properties.BorderCrossings = ptr(crossings)
			feature.Properties.BorderHours = ptr(borderHours)
			railAllowanceHours = termHours + intHours + borderHours
		}

		transit := feature.Properties.DurationHours +
			*feature.Properties.PortHours +
			*feature.Properties.OperationalAllowanceHours +
			*feature.Properties.ConnectionHours +
			railAllowanceHours
		feature.Properties.TransitHours = ptr(transit)

		northAmericanRail := false
		if leg.Mode == ModeRail {
			if railSnapKnown {
				northAmericanRail = railAccessKm <= req.RailNetworkSnapKm && railEgressKm <= req.RailNetworkSnapKm
			} else {
				northAmericanRail, err = e.isNorthAmericanRail(from, to, req)
				if err != nil {
					return nil, err
				}
			}
		}

		cargo := legCargoSlice[i]
		var cargoTonnes *float64
		if cargo.fromMovement {
			cargoTonnes = req.CargoTonnes
		} else if cargo.kg != nil {
			t := *cargo.kg / 1000.0
			cargoTonnes = &t
		}
		if err := applyEmissions(feature, leg, units, req.Emissions, cargoTonnes, cargo.teu, northAmericanRail); err != nil {
			return nil, err
		}
		if cargo.evenSplit && feature.Properties.Co2eKg != nil {
			feature.Properties.Co2eBasis = ptr("even_split")
		}
		if leg.Run != nil {
			r := *leg.Run
			feature.Properties.Run = &r
		}
		if !cargo.fromMovement {
			feature.Properties.CargoKg = copyFloatPtr(cargo.kg)
			feature.Properties.CargoTeu = copyFloatPtr(cargo.teu)
		}

		legResults = append(legResults, &LegResult{
			Sequence: seq,
			Leg:      leg,
			From:     from,
			To:       to,
			Feature:  feature,
			CargoKg:  copyFloatPtr(cargo.kg),
			CargoTeu: copyFloatPtr(cargo.teu),
		})
	}
	return newMovementResult(legResults, unitStr, req.CargoTonnes, req.CargoTeu, topology), nil
}

func (e *RouterEngine) checkRunsJoin(
	req *MovementRequest,
	topology *movementTopology,
	resolvedByCode map[resolveCacheKey]resolvedEntry,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) error {
	from := make([]ResolvedLocation, len(req.Legs))
	to := make([]ResolvedLocation, len(req.Legs))
	for i, leg := range req.Legs {
		fe, err := e.resolveLocation(leg.From, req, resolvedByCode, seaPortCodes, coordOverrides, addFuncs)
		if err != nil {
			return err
		}
		te, err := e.resolveLocation(leg.To, req, resolvedByCode, seaPortCodes, coordOverrides, addFuncs)
		if err != nil {
			return err
		}
		from[i] = fe.loc
		to[i] = te.loc
	}
	for i := range req.Legs {
		for _, p := range topology.predecessors[i] {
			if err := checkLegJoin(topology, false, p, to[p], i, from[i]); err != nil {
				return err
			}
		}
	}
	if len(topology.mainLegs) == 0 && len(topology.deliveryRuns) == 0 {
		ends := make([]int, len(topology.pickupRuns))
		for i, run := range topology.pickupRuns {
			ends[i] = run.legs[len(run.legs)-1]
		}
		if err := checkSamePlace(ends, to, "ends", "Every pickup run must end at the same place."); err != nil {
			return err
		}
	}
	if len(topology.mainLegs) == 0 && len(topology.pickupRuns) == 0 {
		starts := make([]int, len(topology.deliveryRuns))
		for i, run := range topology.deliveryRuns {
			starts[i] = run.legs[0]
		}
		if err := checkSamePlace(starts, from, "starts", "Every delivery run must start at the same place."); err != nil {
			return err
		}
	}
	return nil
}

func checkSamePlace(legs []int, places []ResolvedLocation, verb, rule string) error {
	for j := 1; j < len(legs); j++ {
		first := places[legs[0]]
		other := places[legs[j]]
		if distanceKmUnchecked(first.Coordinate, other.Coordinate) > samePlaceKm {
			return argErrorf("Leg %d %s at %s, but leg %d %s at %s. %s",
				legs[j]+1, verb, other.Label(), legs[0]+1, verb, first.Label(), rule)
		}
	}
	return nil
}

func checkLegJoin(
	topology *movementTopology,
	isChain bool,
	prior int,
	priorEnd ResolvedLocation,
	index int,
	start ResolvedLocation,
) error {
	if distanceKmUnchecked(priorEnd.Coordinate, start.Coordinate) <= samePlaceKm {
		return nil
	}
	reason := "Every pickup run must end, and every delivery run start, where main carriage meets them."
	if isChain || topology.runOf[prior] == topology.runOf[index] {
		reason = "Movement legs must form one continuous chain."
	}
	return argErrorf("Leg %d starts at %s, but leg %d ends at %s. %s",
		index+1, start.Label(), prior+1, priorEnd.Label(), reason)
}

func applyEmissions(
	feature *Feature,
	leg *MovementLeg,
	units DistanceUnit,
	factors *EmissionFactors,
	cargoTonnes *float64,
	cargoTeu *float64,
	northAmericanRail bool,
) error {
	factor, err := units.ConversionFactorFromMeters()
	if err != nil {
		return err
	}
	lengthKm := feature.Properties.Length / (factor * 1000.0)
	var gramsPerTonneKm float64
	if northAmericanRail {
		gramsPerTonneKm = factors.RailNorthAmericaGramsPerTonneKm
	} else {
		gramsPerTonneKm, err = factors.GramsPerTonneKm(leg.Mode, lengthKm, leg.AirService)
		if err != nil {
			return err
		}
	}
	if leg.Mode == ModeAir {
		s, err := leg.AirService.WireString()
		if err != nil {
			return err
		}
		feature.Properties.AirService = ptr(s)
	}
	kgPerTonne := gramsPerTonneKm * lengthKm / 1000.0
	feature.Properties.Co2eGramsPerTonneKm = ptr(gramsPerTonneKm)
	feature.Properties.Co2eKgPerTonne = ptr(kgPerTonne)

	if leg.Mode == ModeSea && cargoTeu != nil {
		feature.Properties.Co2eGramsPerTeuKm = ptr(factors.SeaGramsPerTeuKm)
		feature.Properties.Co2eKg = ptr(factors.SeaGramsPerTeuKm * *cargoTeu * lengthKm / 1000.0)
		feature.Properties.Co2eBasis = ptr("teu")
		return nil
	}

	var containerTonnes *float64
	if cargoTeu != nil && (leg.Mode == ModeRoad || leg.Mode == ModeRail) {
		ct := *cargoTeu * factors.AverageTonnesPerTeu
		containerTonnes = &ct
	}

	if cargoTonnes != nil && !(containerTonnes != nil && *containerTonnes > *cargoTonnes) {
		feature.Properties.Co2eKg = ptr(kgPerTonne * *cargoTonnes)
		feature.Properties.Co2eBasis = ptr("tonnes")
	} else if cargoTeu != nil {
		feature.Properties.Co2eKg = ptr(kgPerTonne * *cargoTeu * factors.AverageTonnesPerTeu)
		feature.Properties.Co2eBasis = ptr("teu_average_weight")
	}

	if containerTonnes != nil {
		charged := *containerTonnes
		if cargoTonnes != nil && *cargoTonnes > charged {
			charged = *cargoTonnes
		}
		feature.Properties.Co2eGramsPerTeuKm = ptr(gramsPerTonneKm * charged / *cargoTeu)
	}
	return nil
}
