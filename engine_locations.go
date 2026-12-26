package traderouter

import (
	"math"
	"strconv"
	"strings"
)

type resolvedEntry struct {
	loc     ResolvedLocation
	warning string
}

// withPortCopy detaches the entry from the port database and from other uses of the same code.
func (r resolvedEntry) withPortCopy() resolvedEntry {
	r.loc.Port = r.loc.Port.clone()
	return r
}

type resolveCacheKey struct {
	code     string
	hasCoord bool
	coord    Coordinate
	name     string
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
		// Only functions that no transport mode uses; named as TradeRouter.Net names them.
		if fn&^(FuncPostalExchange|FuncFixedTransport|FuncBorderCrossing) != 0 {
			return strconv.Itoa(int(fn))
		}
		if fn&FuncPostalExchange != 0 {
			parts = append(parts, "postalexchange")
		}
		if fn&FuncFixedTransport != 0 {
			parts = append(parts, "fixedtransport")
		}
		if fn&FuncBorderCrossing != 0 {
			parts = append(parts, "bordercrossing")
		}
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
