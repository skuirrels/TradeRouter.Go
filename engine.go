package traderouter

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
)

const (
	// portListNamesakeKm is the max distance a same-named port-list entry may lie from UN/LOCODE
	// before being treated as a namesake filed under the same code.
	portListNamesakeKm = 50.0
	// portListSeaAccessKm is the max distance a port-list entry filed under an airport code may lie
	// from the maritime network and still be accepted as a sea port on sea-only movements.
	portListSeaAccessKm = 50.0
	// samePlaceKm is the distance tolerance within which two coordinates are treated as the same place.
	samePlaceKm = 0.001

	additionalFunctionsHint = "If the UN/LOCODE record is incomplete, declare the function in MovementRequest.AdditionalLocationFunctions."
)

// Engine is the service interface for maritime, rail, road, air, and multi-leg movement routing.
type Engine interface {
	Graph() (*MaritimeGraph, error)
	Ports() (*PortDatabase, error)
	CalculateRoute(origin, destination Coordinate, opts *Options) (*Feature, error)
	CalculateRoutes(origin, destination Coordinate, opts *Options) ([]*Feature, error)
	CalculateRouteLonLat(originLon, originLat, destLon, destLat float64, opts *Options) (*Feature, error)
	CalculateRouteByCode(originPortCode, destPortCode string, opts *Options) (*Feature, error)
	CalculateMovement(req *MovementRequest) (*MovementResult, error)
	CalculateMovementContext(ctx context.Context, req *MovementRequest) (*MovementResult, error)
	Locate(code string) (ResolvedLocation, error)
}

// RouterEngine is the default thread-safe implementation of Engine backed by lazily loaded datasets.
type RouterEngine struct {
	maritimeDistanceSource string

	// graph and ports run a caller-supplied factory once. A factory that panics panics again with
	// the same value on every later call.
	graph func() (*MaritimeGraph, error)
	ports func() (*PortDatabase, error)

	unLocodesOnce sync.Once
	unLocodesVal  *UnLocodeDatabase
	unLocodesErr  error

	airportsOnce sync.Once
	airportsVal  *AirportDatabase
	airportsErr  error

	aliasesOnce sync.Once
	aliasesVal  map[string]string
	aliasesErr  error

	railGraphOnce sync.Once
	railGraphVal  *MaritimeGraph
	railGraphErr  error

	railHubsOnce sync.Once
	railHubsVal  *RailHubDatabase
	railHubsErr  error
}

var (
	defaultEngineOnce sync.Once
	defaultEngineVal  *RouterEngine
)

// DefaultEngine returns the global singleton RouterEngine using embedded datasets.
func DefaultEngine() *RouterEngine {
	defaultEngineOnce.Do(func() {
		defaultEngineVal = newRouterEngine(LoadMaritimeGraph, LoadPortDatabase, "marnet")
	})
	return defaultEngineVal
}

// NewEngine constructs a RouterEngine backed by pre-built custom graph and port instances.
// graph must already be finalized with BuildIndex().
func NewEngine(graph *MaritimeGraph, ports *PortDatabase) (*RouterEngine, error) {
	if graph == nil {
		return nil, argErrorf("graph cannot be nil")
	}
	if ports == nil {
		return nil, argErrorf("ports cannot be nil")
	}
	if !graph.IsReadOnly() {
		return nil, argErrorf("The custom graph must be finalized with BuildIndex() before it is used by an engine.")
	}
	return newRouterEngine(
		func() (*MaritimeGraph, error) { return graph, nil },
		func() (*PortDatabase, error) { return ports, nil },
		"custom_graph",
	), nil
}

// NewLazyEngine constructs a RouterEngine whose custom graph and port database are built once on first use.
func NewLazyEngine(
	graphFactory func() (*MaritimeGraph, error),
	portsFactory func() (*PortDatabase, error),
) (*RouterEngine, error) {
	if graphFactory == nil {
		return nil, argErrorf("graphFactory cannot be nil")
	}
	if portsFactory == nil {
		return nil, argErrorf("portsFactory cannot be nil")
	}
	return newRouterEngine(graphFactory, portsFactory, "custom_graph"), nil
}

func newRouterEngine(
	graphFactory func() (*MaritimeGraph, error),
	portsFactory func() (*PortDatabase, error),
	distanceSource string,
) *RouterEngine {
	return &RouterEngine{
		maritimeDistanceSource: distanceSource,
		graph:                  sync.OnceValues(func() (*MaritimeGraph, error) { return buildGraph(graphFactory) }),
		ports:                  sync.OnceValues(func() (*PortDatabase, error) { return buildPorts(portsFactory) }),
	}
}

func buildGraph(factory func() (*MaritimeGraph, error)) (*MaritimeGraph, error) {
	g, err := factory()
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, opErrorf("The graph factory returned nil.")
	}
	if !g.IsReadOnly() {
		return nil, opErrorf("The graph factory must return a graph finalized with BuildIndex().")
	}
	return g, nil
}

func buildPorts(factory func() (*PortDatabase, error)) (*PortDatabase, error) {
	p, err := factory()
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, opErrorf("The port factory returned null.")
	}
	return p, nil
}

// Graph returns the lazily loaded maritime navigation graph.
func (e *RouterEngine) Graph() (*MaritimeGraph, error) {
	if e.graph == nil {
		return nil, opErrorf("The graph factory returned nil.")
	}
	return e.graph()
}

// Ports returns the lazily loaded port database.
func (e *RouterEngine) Ports() (*PortDatabase, error) {
	if e.ports == nil {
		return nil, opErrorf("The port factory returned nil.")
	}
	return e.ports()
}

// UnLocodes returns the lazily loaded UN/LOCODE database.
func (e *RouterEngine) UnLocodes() (*UnLocodeDatabase, error) {
	e.unLocodesOnce.Do(func() {
		e.unLocodesVal, e.unLocodesErr = LoadUnLocodes()
	})
	return e.unLocodesVal, e.unLocodesErr
}

// Airports returns the lazily loaded airport database derived from UnLocodes.
func (e *RouterEngine) Airports() (*AirportDatabase, error) {
	e.airportsOnce.Do(func() {
		u, err := e.UnLocodes()
		if err != nil {
			e.airportsErr = err
			return
		}
		e.airportsVal, e.airportsErr = AirportDatabaseFromUnLocodes(u)
	})
	return e.airportsVal, e.airportsErr
}

// RailHubs returns the lazily loaded US freight rail hub database.
func (e *RouterEngine) RailHubs() (*RailHubDatabase, error) {
	e.railHubsOnce.Do(func() {
		e.railHubsVal, e.railHubsErr = LoadRailHubs()
	})
	return e.railHubsVal, e.railHubsErr
}

// RailGraph returns the lazily loaded North American rail graph (BTS NARN).
func (e *RouterEngine) RailGraph() (*MaritimeGraph, error) {
	e.railGraphOnce.Do(func() {
		e.railGraphVal, e.railGraphErr = LoadRailGraph()
	})
	return e.railGraphVal, e.railGraphErr
}

func (e *RouterEngine) portCodeAliases() (map[string]string, error) {
	e.aliasesOnce.Do(func() {
		e.aliasesVal, e.aliasesErr = LoadPortCodeAliases()
	})
	return e.aliasesVal, e.aliasesErr
}

// CalculateRoute calculates the shortest maritime route between origin and destination coordinates.
func (e *RouterEngine) CalculateRoute(origin, destination Coordinate, opts *Options) (*Feature, error) {
	routes, err := e.CalculateRoutes(origin, destination, opts)
	if err != nil {
		return nil, err
	}
	return routes[0], nil
}

// CalculateRouteLonLat calculates the shortest maritime route between lon/lat coordinates.
func (e *RouterEngine) CalculateRouteLonLat(originLon, originLat, destLon, destLat float64, opts *Options) (*Feature, error) {
	return e.CalculateRoute(
		Coordinate{Longitude: originLon, Latitude: originLat},
		Coordinate{Longitude: destLon, Latitude: destLat},
		opts,
	)
}

// CalculateRouteByCode calculates the shortest maritime route between two port codes (or aliases).
func (e *RouterEngine) CalculateRouteByCode(originPortCode, destPortCode string, opts *Options) (*Feature, error) {
	originPort, err := e.getPortByCodeOrAlias(originPortCode)
	if err != nil {
		return nil, err
	}
	if originPort == nil {
		return nil, argErrorf("Port '%s' not found in port database.", originPortCode)
	}
	destPort, err := e.getPortByCodeOrAlias(destPortCode)
	if err != nil {
		return nil, err
	}
	if destPort == nil {
		return nil, argErrorf("Port '%s' not found in port database.", destPortCode)
	}
	feature, err := e.CalculateRoute(originPort.Coordinate, destPort.Coordinate, opts)
	if err != nil {
		return nil, err
	}
	feature.Properties.PortOrigin = originPort.clone()
	feature.Properties.PortDest = destPort.clone()
	return feature, nil
}

func (e *RouterEngine) getPortByCodeOrAlias(portCode string) (*Port, error) {
	trimmed := strings.TrimSpace(portCode)
	if trimmed == "" {
		return nil, argErrorf("portCode cannot be blank")
	}
	unLocodes, err := e.UnLocodes()
	if err != nil {
		return nil, err
	}
	port, err := e.selectPortRecord(trimmed, unLocodes.lookup(trimmed))
	if err != nil || port != nil {
		return port, err
	}
	aliases, err := e.portCodeAliases()
	if err != nil {
		return nil, err
	}
	alias, ok := aliases[strings.ToUpper(trimmed)]
	if !ok {
		return nil, nil
	}
	return e.selectPortRecord(alias, unLocodes.lookup(alias))
}

// selectPortRecord returns the live database record; clone it before it reaches a caller.
func (e *RouterEngine) selectPortRecord(code string, unLocode *UnLocode) (*Port, error) {
	ports, err := e.Ports()
	if err != nil {
		return nil, err
	}
	candidates, err := ports.candidates(code)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if unLocode != nil && unLocode.Coordinate != nil {
		return ports.candidateNear(code, *unLocode.Coordinate)
	}
	var spread float64
	for _, a := range candidates {
		for _, b := range candidates {
			if d := distanceKmUnchecked(a.Coordinate, b.Coordinate); d > spread {
				spread = d
			}
		}
	}
	if spread > portListNamesakeKm {
		return nil, argErrorf(
			"Port code '%s' has %d port-list records up to %s km apart, and UN/LOCODE publishes no position to choose between them. Supply the location as a coordinate.",
			strings.ToUpper(code), len(candidates), formatNumberCommas(spread, 0))
	}
	for _, p := range candidates {
		if p.IsTerminal() {
			return p, nil
		}
	}
	return candidates[0], nil
}

var emptyRestrictions = map[string]struct{}{}

// CalculateRoutes computes one or more maritime routes between origin and destination.
// Multiple features are returned when area-based port matrices match multiple ports.
func (e *RouterEngine) CalculateRoutes(origin, destination Coordinate, opts *Options) ([]*Feature, error) {
	if err := origin.Validate(); err != nil {
		return nil, err
	}
	if err := destination.Validate(); err != nil {
		return nil, err
	}
	var effOpts Options
	if opts == nil {
		effOpts = Options{
			Units:                  UnitKm,
			SpeedKnots:             DefaultSpeedKnots,
			Restrictions:           emptyRestrictions,
			Algorithm:              "dijkstra",
			NetworkAccessWarningKm: DefaultNetworkAccessWarningKm,
		}
	} else {
		effOpts = *opts
	}
	if err := effOpts.Validate(); err != nil {
		return nil, err
	}
	var blockedMask uint16
	if !effOpts.AllowNorthwest {
		blockedMask |= passageBits[PassageNorthwest]
	}
	for r := range effOpts.Restrictions {
		blockedMask |= passageBit(r)
	}
	graph, err := e.Graph()
	if err != nil {
		return nil, err
	}
	unitStr, err := effOpts.Units.UnitString()
	if err != nil {
		return nil, err
	}
	unitFactor, err := effOpts.Units.ConversionFactorFromMeters()
	if err != nil {
		return nil, err
	}

	var singlePair [1]PortPair
	portMatrix := singlePair[:]
	if effOpts.IncludePorts {
		ports, err := e.Ports()
		if err != nil {
			return nil, err
		}
		portMatrix, err = ports.GetSelectedPortMatrix(origin, destination, effOpts.PortParameters)
		if err != nil {
			return nil, err
		}
		if len(portMatrix) == 0 {
			portMatrix = singlePair[:]
		}
	}

	results := make([]*Feature, 0, len(portMatrix))
	for _, pair := range portMatrix {
		routedOrigin := origin
		if pair.Origin != nil {
			routedOrigin = pair.Origin.Coordinate
		}
		routedDest := destination
		if pair.Dest != nil {
			routedDest = pair.Dest.Coordinate
		}

		lengthKm, shortestPath, err := graph.shortestPathMasked(routedOrigin, routedDest, blockedMask, nil, effOpts.Algorithm)
		if err != nil {
			return nil, err
		}

		routed := len(shortestPath) > 0 && !math.IsInf(lengthKm, 0) && !math.IsNaN(lengthKm)
		var originAccessKm, destAccessKm float64
		singleNode := false
		var normalizedCoords []Coordinate
		var traversedPassages []string
		if routed {
			originAccessKm = distanceKmUnchecked(origin, shortestPath[0])
			destAccessKm = distanceKmUnchecked(destination, shortestPath[len(shortestPath)-1])
			singleNode = len(shortestPath) == 1

			var head [2]Coordinate
			headLen := 0
			var tail [2]Coordinate
			tailLen := 0
			var body []Coordinate

			if singleNode {
				firstCoord := routedOrigin
				lastCoord := routedDest
				if effOpts.AppendOriginDestination && origin != firstCoord {
					head[headLen] = origin
					headLen++
				}
				head[headLen] = routedOrigin
				headLen++
				tail[tailLen] = routedDest
				tailLen++
				if effOpts.AppendOriginDestination && destination != lastCoord {
					tail[tailLen] = destination
					tailLen++
				}
			} else {
				body = shortestPath
				firstCoord := body[0]
				lastCoord := body[len(body)-1]
				hasPortOrigin := effOpts.IncludePorts && routedOrigin != firstCoord
				if hasPortOrigin {
					firstCoord = routedOrigin
				}
				if effOpts.AppendOriginDestination && origin != firstCoord {
					head[headLen] = origin
					headLen++
				}
				if hasPortOrigin {
					head[headLen] = routedOrigin
					headLen++
				}
				if effOpts.IncludePorts && routedDest != lastCoord {
					tail[tailLen] = routedDest
					tailLen++
					lastCoord = routedDest
				}
				if effOpts.AppendOriginDestination && destination != lastCoord {
					tail[tailLen] = destination
					tailLen++
				}
			}

			totalPts := headLen + len(body) + tailLen
			normalizedCoords = make([]Coordinate, 0, totalPts)
			normalizedCoords = append(normalizedCoords, head[:headLen]...)
			normalizedCoords = append(normalizedCoords, body...)
			normalizedCoords = append(normalizedCoords, tail[:tailLen]...)

			if effOpts.ReturnPassages {
				for i := 1; i < len(normalizedCoords); i++ {
					if p := graph.GetPassageByCoord(normalizedCoords[i-1], normalizedCoords[i]); p != "" {
						traversedPassages = append(traversedPassages, p)
					}
				}
			}
			for i := 1; i < len(normalizedCoords); i++ {
				normalizedCoords[i] = NormalizeLineString(&normalizedCoords[i-1], normalizedCoords[i])
			}
		}

		var totalLength, duration float64
		if len(normalizedCoords) > 1 {
			for i := 0; i < len(normalizedCoords)-1; i++ {
				totalLength += distanceMetersUnchecked(normalizedCoords[i], normalizedCoords[i+1]) * unitFactor
			}
		}
		if totalLength > 0 {
			duration, err = CalculateDurationHours(effOpts.SpeedKnots, totalLength, effOpts.Units)
			if err != nil {
				return nil, err
			}
		}

		geom, err := GeometryFromCoordinates(normalizedCoords)
		if err != nil {
			return nil, err
		}

		var passagesPtr *[]string
		if effOpts.ReturnPassages {
			valid := FilterValidPassages(traversedPassages)
			passagesPtr = &valid
		}
		var seaAreasPtr *[]SeaAreaTraversal
		if effOpts.ReturnSeaAreas {
			idx, err := getDefaultSeaAreaIndex()
			if err != nil {
				return nil, err
			}
			areas := idx.traverse(normalizedCoords)
			seaAreasPtr = &areas
		}

		var portOrigin, portDest *Port
		if effOpts.IncludePorts {
			portOrigin = pair.Origin.clone()
			portDest = pair.Dest.clone()
		}

		warning := describeNetworkAccess("", originAccessKm, "", destAccessKm,
			effOpts.NetworkAccessWarningKm, singleNode, effOpts.AppendOriginDestination)

		// One allocation per route: callers may write through these pointers.
		provenance := &struct{ distanceBasis, distanceSource, durationBasis, geometryBasis string }{
			"maritime_network", e.maritimeDistanceSource, "assumed_speed", "maritime_network",
		}
		props := RouteProperties{
			Length:                  totalLength,
			Units:                   unitStr,
			DurationHours:           duration,
			DistanceBasis:           &provenance.distanceBasis,
			DistanceSource:          &provenance.distanceSource,
			DistanceWarning:         warning,
			DurationBasis:           &provenance.durationBasis,
			GeometryBasis:           &provenance.geometryBasis,
			PortOrigin:              portOrigin,
			PortDest:                portDest,
			TraversedPassages:       passagesPtr,
			TraversedSeaAreas:       seaAreasPtr,
			originNetworkAccessKm:   originAccessKm,
			destNetworkAccessKm:     destAccessKm,
			networkAccessSingleNode: singleNode,
		}
		results = append(results, &Feature{
			Geometry:   geom,
			Properties: props,
		})
	}
	return results, nil
}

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

type resolvedEntry struct {
	loc     ResolvedLocation
	warning string
}

// withPortCopy detaches the entry from the port database and from other uses of the same code.
func (r resolvedEntry) withPortCopy() resolvedEntry {
	r.loc.Port = r.loc.Port.clone()
	return r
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

type resolveCacheKey struct {
	code     string
	hasCoord bool
	coord    Coordinate
	name     string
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

func codesUsedOnlyAsSeaPorts(req *MovementRequest) map[string]struct{} {
	sea := make(map[string]struct{})
	air := make(map[string]struct{})
	add := func(loc Location, kind WaypointKind, mode TransportMode) {
		if loc.Code == "" {
			return
		}
		code := strings.ToUpper(loc.Code)
		if mode == ModeSea || kind == WaypointPort {
			sea[code] = struct{}{}
		}
		if mode == ModeAir || kind == WaypointAirport {
			air[code] = struct{}{}
		}
	}
	for _, leg := range req.Legs {
		add(leg.From, leg.FromKind, leg.Mode)
		add(leg.To, leg.ToKind, leg.Mode)
	}
	for code := range air {
		delete(sea, code)
	}
	return sea
}

func (e *RouterEngine) resolveLocation(
	loc Location,
	req *MovementRequest,
	cache map[resolveCacheKey]resolvedEntry,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) (resolvedEntry, error) {
	if loc.Code == "" {
		res, err := e.resolveUncached(loc, req, seaPortCodes, coordOverrides, addFuncs)
		if err != nil {
			return resolvedEntry{}, err
		}
		if err := res.loc.Coordinate.Validate(); err != nil {
			return resolvedEntry{}, err
		}
		return res, nil
	}

	key := resolveCacheKey{
		code:     strings.ToUpper(loc.Code),
		hasCoord: loc.Coordinate != nil,
		name:     loc.Name,
	}
	if loc.Coordinate != nil {
		key.coord = *loc.Coordinate
	}
	if cached, ok := cache[key]; ok {
		return cached.withPortCopy(), nil
	}
	res, err := e.resolveUncached(loc, req, seaPortCodes, coordOverrides, addFuncs)
	if err != nil {
		return resolvedEntry{}, err
	}
	if err := res.loc.Coordinate.Validate(); err != nil {
		return resolvedEntry{}, err
	}
	cache[key] = res
	return res.withPortCopy(), nil
}

func isPlaceholderCoord(c Coordinate) bool {
	return c.Longitude == 0.0 && c.Latitude == 0.0
}

func (e *RouterEngine) resolveUncached(
	loc Location,
	req *MovementRequest,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) (resolvedEntry, error) {
	if loc.Coordinate == nil {
		return e.resolveCodeWithOverride(loc.Code, req, seaPortCodes, coordOverrides, addFuncs)
	}
	given := *loc.Coordinate
	if isPlaceholderCoord(given) {
		return e.resolvePlaceholder(loc, given, req, seaPortCodes, coordOverrides, addFuncs)
	}
	resolved, err := e.atGivenCoordinate(loc.Code, loc.Name, given)
	if err != nil {
		return resolvedEntry{}, err
	}
	var warn string
	if loc.Code != "" {
		warn = e.describeCoordinateMismatch(loc.Code, given, req, seaPortCodes, coordOverrides, addFuncs)
	}
	return resolvedEntry{loc: resolved, warning: warn}, nil
}

func (e *RouterEngine) atGivenCoordinate(code, name string, coord Coordinate) (ResolvedLocation, error) {
	var knownPort *Port
	var knownLoc *UnLocode
	if code != "" {
		ports, err := e.Ports()
		if err != nil {
			return ResolvedLocation{}, err
		}
		if err := coord.Validate(); err == nil {
			knownPort, err = ports.candidateNear(code, coord)
			if err != nil {
				return ResolvedLocation{}, err
			}
		}
		unLocodes, err := e.UnLocodes()
		if err != nil {
			return ResolvedLocation{}, err
		}
		knownLoc = unLocodes.lookup(code)
	}
	resolvedName := name
	if resolvedName == "" && knownLoc != nil {
		resolvedName = knownLoc.Name
	}
	if resolvedName == "" && knownPort != nil {
		resolvedName = knownPort.Name
	}
	var hasFn bool
	var fn LocationFunctions
	if knownLoc != nil {
		hasFn = true
		fn = knownLoc.Functions
	} else if knownPort != nil {
		hasFn = true
		fn = FuncSeaPort
	}
	return ResolvedLocation{
		Code:         code,
		Name:         resolvedName,
		Coordinate:   coord,
		Source:       "coordinates",
		HasFunctions: hasFn,
		Functions:    fn,
	}, nil
}

func (e *RouterEngine) resolvePlaceholder(
	loc Location,
	given Coordinate,
	req *MovementRequest,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) (resolvedEntry, error) {
	if loc.Code == "" {
		subject := "Coordinates (0, 0)"
		if loc.Name != "" {
			subject = "Coordinates (0, 0) given for " + loc.Name
		}
		res, err := e.atGivenCoordinate("", loc.Name, given)
		if err != nil {
			return resolvedEntry{}, err
		}
		return resolvedEntry{
			loc:     res,
			warning: subject + " are usually a placeholder for a missing position; they were used as given.",
		}, nil
	}

	code := loc.Code
	usedAsGiven := "Coordinates (0, 0) given for " + code +
		" are usually a placeholder, but " + code + " has no listed position to use instead, so they were used as given."

	byCode, err := e.resolveCodeWithOverride(code, req, seaPortCodes, coordOverrides, addFuncs)
	if err != nil {
		res, err2 := e.atGivenCoordinate(code, loc.Name, given)
		if err2 != nil {
			return resolvedEntry{}, err2
		}
		return resolvedEntry{loc: res, warning: usedAsGiven}, nil
	}
	if loc.Name != "" {
		byCode.loc.Name = loc.Name
	}
	if isPlaceholderCoord(byCode.loc.Coordinate) {
		return resolvedEntry{loc: byCode.loc, warning: joinWarnings(usedAsGiven, byCode.warning)}, nil
	}
	src := "the code's own position was used"
	if ov, ok := coordOverrides[strings.ToUpper(code)]; ok && !isPlaceholderCoord(ov) {
		src = "its position in MovementRequest.Coordinates was used"
	}
	return resolvedEntry{
		loc:     byCode.loc,
		warning: joinWarnings("Coordinates (0, 0) given for "+code+" are a placeholder and were ignored; "+src+".", byCode.warning),
	}, nil
}

func (e *RouterEngine) resolveCodeWithOverride(
	code string,
	req *MovementRequest,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) (resolvedEntry, error) {
	upper := strings.ToUpper(code)
	declaredSea := addFuncs[upper]&FuncSeaPort != 0
	_, usedAsSea := seaPortCodes[upper]

	entry, hasOverride := coordOverrides[upper]
	if !hasOverride {
		loc, err := e.resolveCode(code, req.Resolver, declaredSea, usedAsSea)
		if err != nil {
			return resolvedEntry{}, err
		}
		return resolvedEntry{loc: loc}, nil
	}
	if !isPlaceholderCoord(entry) {
		loc, err := e.atGivenCoordinate(code, "", entry)
		if err != nil {
			return resolvedEntry{}, err
		}
		return resolvedEntry{loc: loc}, nil
	}
	loc, err := e.resolveCode(code, req.Resolver, declaredSea, usedAsSea)
	if err != nil {
		fallback, err2 := e.atGivenCoordinate(code, "", entry)
		if err2 != nil {
			return resolvedEntry{}, err2
		}
		return resolvedEntry{
			loc:     fallback,
			warning: "MovementRequest.Coordinates gives (0, 0) for " + code + ", usually a placeholder, but " + code + " has no listed position to use instead, so it was used as given.",
		}, nil
	}
	return resolvedEntry{
		loc:     loc,
		warning: "MovementRequest.Coordinates gives (0, 0) for " + code + ", a placeholder, so it was ignored and the code's own position was used.",
	}, nil
}

func (e *RouterEngine) describeCoordinateMismatch(
	code string,
	given Coordinate,
	req *MovementRequest,
	seaPortCodes map[string]struct{},
	coordOverrides map[string]Coordinate,
	addFuncs map[string]LocationFunctions,
) string {
	if math.IsInf(req.CoordinateCodeToleranceKm, 1) {
		return ""
	}
	upper := strings.ToUpper(code)
	var ref Coordinate
	var described string
	if ov, ok := coordOverrides[upper]; ok && !isPlaceholderCoord(ov) {
		ref = ov
		described = "its position in MovementRequest.Coordinates"
	} else {
		declaredSea := addFuncs[upper]&FuncSeaPort != 0
		_, usedAsSea := seaPortCodes[upper]
		listed, err := e.resolveCode(code, nil, declaredSea, usedAsSea)
		if err != nil {
			return ""
		}
		ref = listed.Coordinate
		if listed.Name == "" {
			described = "its listed position"
		} else {
			described = "its listed position (" + listed.Name + ")"
		}
	}
	gapKm, err := DistanceKm(given, ref)
	if err != nil || gapKm <= req.CoordinateCodeToleranceKm {
		return ""
	}
	return "Coordinates given for " + code + " lie " + formatNumberCommas(gapKm, 0) +
		" km from " + described + ", beyond the " + formatNumberCommas(req.CoordinateCodeToleranceKm, 0) +
		" km tolerance; the coordinates were used. Check that the code and coordinates name the same place."
}

// Locate resolves a UN/LOCODE to a position using the embedded port list and UN/LOCODE list.
func (e *RouterEngine) Locate(code string) (ResolvedLocation, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return ResolvedLocation{}, argErrorf("code cannot be blank")
	}
	loc, err := e.resolveCode(strings.ToUpper(trimmed), nil, false, false)
	loc.Port = loc.Port.clone()
	return loc, err
}

func (e *RouterEngine) resolveCode(code string, resolver LocationResolver, declaredSeaPort, usedAsSeaPort bool) (ResolvedLocation, error) {
	unLocodes, err := e.UnLocodes()
	if err != nil {
		return ResolvedLocation{}, err
	}
	unLocode := unLocodes.lookup(code)
	port, err := e.selectPortRecord(code, unLocode)
	if err != nil {
		return ResolvedLocation{}, err
	}

	namedAirport := unLocode != nil && unLocode.Coordinate != nil && isNamedAirport(unLocode)
	meansSeaPort := declaredSeaPort
	if !meansSeaPort && usedAsSeaPort && port != nil {
		reaches, err := e.reachesSeaNetwork(port)
		if err != nil {
			return ResolvedLocation{}, err
		}
		meansSeaPort = reaches
	}
	portIsOtherFacility := !meansSeaPort && namedAirport

	if port != nil && !portIsOtherFacility &&
		(unLocode == nil || namesAgree(port.Name, unLocode.Name)) &&
		(unLocode == nil || unLocode.Coordinate == nil || distanceKmUnchecked(port.Coordinate, *unLocode.Coordinate) <= portListNamesakeKm) {
		fn := FuncSeaPort
		if unLocode != nil {
			fn = unLocode.Functions
		}
		if namedAirport {
			fn |= FuncSeaPort
		}
		return ResolvedLocation{
			Code:         code,
			Name:         port.Name,
			Coordinate:   port.Coordinate,
			Port:         port,
			Source:       "ports",
			HasFunctions: true,
			Functions:    fn,
		}, nil
	}

	if unLocode != nil && unLocode.Coordinate != nil {
		return ResolvedLocation{
			Code:         code,
			Name:         unLocode.Name,
			Coordinate:   *unLocode.Coordinate,
			Source:       "unlocode",
			HasFunctions: true,
			Functions:    unLocode.Functions,
		}, nil
	}

	portIsNamesake := port != nil && unLocode != nil && !namesProbablyAgree(port.Name, unLocode.Name)
	if port != nil && !portIsNamesake {
		fn := FuncSeaPort
		if unLocode != nil {
			fn = unLocode.Functions
		}
		return ResolvedLocation{
			Code:         code,
			Name:         port.Name,
			Coordinate:   port.Coordinate,
			Port:         port,
			Source:       "ports",
			HasFunctions: true,
			Functions:    fn,
		}, nil
	}

	if resolver != nil {
		if coord, name, ok := resolver.TryResolve(code); ok {
			return ResolvedLocation{
				Code:       code,
				Name:       name,
				Coordinate: coord,
				Source:     "resolver",
			}, nil
		}
	}

	var known string
	if unLocode != nil {
		known = "UN/LOCODE knows '" + code + "' as " + unLocode.Name + " (" + describeFunctions(unLocode.Functions) + ") but publishes no coordinates for it."
	} else {
		known = "Location '" + code + "' is in neither the embedded port list nor the UN/LOCODE list."
	}
	if portIsNamesake {
		known += " The port list's " + code + ", " + port.Name + ", is a different place."
	}
	return ResolvedLocation{}, argErrorf("%s Add its coordinate to MovementRequest.Coordinates or supply a LocationResolver.", known)
}

func (e *RouterEngine) reachesSeaNetwork(port *Port) (bool, error) {
	graph, err := e.Graph()
	if err != nil {
		return false, err
	}
	nodeID, err := graph.FindNearestNode(port.Coordinate)
	if err != nil {
		return false, err
	}
	return distanceKmUnchecked(port.Coordinate, graph.nodeCoords[nodeID]) <= portListSeaAccessKm, nil
}

func isNamedAirport(u *UnLocode) bool {
	return u.Functions&FuncAirport != 0 && u.Functions&FuncSeaPort == 0 && hasAirportWord(u.Name)
}

func describeFunctions(fn LocationFunctions) string {
	if fn == FuncNone {
		return "no recorded function"
	}
	var parts []string
	if fn&FuncSeaPort != 0 {
		parts = append(parts, "sea port")
	}
	if fn&FuncAirport != 0 {
		parts = append(parts, "airport")
	}
	if fn&FuncRailTerminal != 0 {
		parts = append(parts, "rail terminal")
	}
	if fn&FuncRoadTerminal != 0 {
		parts = append(parts, "road terminal")
	}
	if fn&FuncMultimodal != 0 {
		parts = append(parts, "multimodal")
	}
	if len(parts) == 0 {
		return "other"
	}
	return strings.Join(parts, ", ")
}

func joinWarnings(first, second string) string {
	if first == "" {
		return second
	}
	if second == "" {
		return first
	}
	return first + " " + second
}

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
