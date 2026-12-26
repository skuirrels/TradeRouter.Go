package traderouter

import (
	"context"
	"math"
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
