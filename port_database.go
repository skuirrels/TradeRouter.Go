package traderouter

import (
	"math"
	"sort"
	"strings"
)

// PortParameters configures filtering, selection, and polygon-weighting of maritime ports.
type PortParameters struct {
	OnlyTerminals     bool
	CountryPol        string
	CountryPod        string
	CountryRestricted bool
	Strict            bool
	StrictArea        bool
	PortsInAreasFrom  []*AreaFeature
	PortsInAreasTo    []*AreaFeature
	PortsInAreas      []*AreaFeature
}

// NewPortParameters returns PortParameters with defaults matching TradeRouter.Net (Strict: true, StrictArea: true).
func NewPortParameters() *PortParameters {
	return &PortParameters{
		Strict:     true,
		StrictArea: true,
	}
}

// Clone returns a snapshot whose area slices cannot be mutated through the source.
func (p *PortParameters) Clone() *PortParameters {
	if p == nil {
		return nil
	}
	return &PortParameters{
		OnlyTerminals:     p.OnlyTerminals,
		CountryPol:        p.CountryPol,
		CountryPod:        p.CountryPod,
		CountryRestricted: p.CountryRestricted,
		Strict:            p.Strict,
		StrictArea:        p.StrictArea,
		PortsInAreasFrom:  cloneAreaSlice(p.PortsInAreasFrom),
		PortsInAreasTo:    cloneAreaSlice(p.PortsInAreasTo),
		PortsInAreas:      cloneAreaSlice(p.PortsInAreas),
	}
}

// Validate checks that no area slice contains nil entries.
func (p *PortParameters) Validate() error {
	if p == nil {
		return nil
	}
	if err := validateAreas(p.PortsInAreasFrom, "PortsInAreasFrom"); err != nil {
		return err
	}
	if err := validateAreas(p.PortsInAreasTo, "PortsInAreasTo"); err != nil {
		return err
	}
	return validateAreas(p.PortsInAreas, "PortsInAreas")
}

func cloneAreaSlice(s []*AreaFeature) []*AreaFeature {
	if s == nil {
		return nil
	}
	out := make([]*AreaFeature, len(s))
	copy(out, s)
	return out
}

func validateAreas(areas []*AreaFeature, name string) error {
	for _, a := range areas {
		if a == nil {
			return argErrorf("%s cannot contain nil areas.", name)
		}
	}
	return nil
}

// PortPair holds a matched origin and destination port for route calculation.
type PortPair struct {
	Origin *Port
	Dest   *Port
}

// PortDatabase holds world maritime ports indexed by code and a spherical 3D KD-tree.
// It is immutable: ports are copied in, and every exported lookup returns independent copies.
type PortDatabase struct {
	ports       []*Port
	portsByCode map[string][]*Port
	kdTree      *KDTree[*Port]
}

// NewPortDatabase validates ports and builds the spatial and code indices.
func NewPortDatabase(ports []*Port) (*PortDatabase, error) {
	return newPortDatabaseOwning(clonePorts(ports))
}

// newPortDatabaseOwning indexes ports without copying them. The caller must not retain them.
func newPortDatabaseOwning(ports []*Port) (*PortDatabase, error) {
	list := make([]*Port, len(ports))
	byCode := make(map[string][]*Port, len(ports))
	treeItems := make([]KDItem[*Port], len(ports))

	for i, p := range ports {
		if p == nil {
			return nil, argErrorf("port entry %d cannot be nil", i)
		}
		if err := p.Coordinate.Validate(); err != nil {
			return nil, err
		}
		if p.ToCountries == nil {
			return nil, argErrorf("port '%s' has a nil destination-country list", p.PortCode)
		}
		if math.IsNaN(p.TerminalFlag) || math.IsInf(p.TerminalFlag, 0) {
			return nil, argErrorf("port '%s' has a non-finite terminal flag", p.PortCode)
		}
		list[i] = p
		treeItems[i] = KDItem[*Port]{Point: p.Coordinate, Value: p}
		if p.PortCode != "" {
			key := strings.ToUpper(p.PortCode)
			byCode[key] = append(byCode[key], p)
		}
	}

	tree, err := NewKDTree(treeItems)
	if err != nil {
		return nil, err
	}
	return &PortDatabase{
		ports:       list,
		portsByCode: byCode,
		kdTree:      tree,
	}, nil
}

// Count returns the total number of port records.
func (db *PortDatabase) Count() int {
	return len(db.ports)
}

// All returns copies of all port records in load order.
func (db *PortDatabase) All() []*Port {
	return clonePorts(db.ports)
}

// GetByCodeCandidates returns copies of all port records matching portCode (case-insensitive).
func (db *PortDatabase) GetByCodeCandidates(portCode string) ([]*Port, error) {
	candidates, err := db.candidates(portCode)
	return clonePorts(candidates), err
}

// candidates returns the live records for portCode; callers must not modify or expose them.
func (db *PortDatabase) candidates(portCode string) ([]*Port, error) {
	if strings.TrimSpace(portCode) == "" {
		return nil, argErrorf("portCode cannot be blank")
	}
	key := strings.ToUpper(strings.TrimSpace(portCode))
	return db.portsByCode[key], nil
}

// GetByCode returns the unique port matching portCode, nil if absent, or an error if ambiguous.
func (db *PortDatabase) GetByCode(portCode string) (*Port, error) {
	candidates, err := db.candidates(portCode)
	if err != nil {
		return nil, err
	}
	switch len(candidates) {
	case 0:
		return nil, nil
	case 1:
		return candidates[0].clone(), nil
	default:
		return nil, opErrorf(
			"Port code '%s' is ambiguous (%d records). Use GetByCodeNear(code, near) to select the geographically nearest record.",
			strings.ToUpper(strings.TrimSpace(portCode)), len(candidates))
	}
}

// GetByCodeNear returns the port record for portCode closest to near, or nil if absent.
func (db *PortDatabase) GetByCodeNear(portCode string, near Coordinate) (*Port, error) {
	port, err := db.candidateNear(portCode, near)
	return port.clone(), err
}

// candidateNear is GetByCodeNear returning the live record; callers must not modify or expose it.
func (db *PortDatabase) candidateNear(portCode string, near Coordinate) (*Port, error) {
	if err := near.Validate(); err != nil {
		return nil, err
	}
	candidates, err := db.candidates(portCode)
	if err != nil {
		return nil, err
	}
	var best *Port
	bestDistSq := math.Inf(1)
	for _, c := range candidates {
		dSq := unitSphereDistanceSquaredUnchecked(near, c.Coordinate)
		if dSq < bestDistSq {
			bestDistSq = dSq
			best = c
		}
	}
	return best, nil
}

// FindNearestPort finds the nearest port to coord using the spherical KD-tree.
func (db *PortDatabase) FindNearestPort(coord Coordinate) (*Port, error) {
	item, ok, err := db.kdTree.Query(coord)
	if err != nil || !ok {
		return nil, err
	}
	return item.Value.clone(), nil
}

// QueryClosestPort returns the closest port matching the supplied terminal and country filters.
func (db *PortDatabase) QueryClosestPort(
	point Coordinate,
	onlyTerminals bool,
	country string,
	toCountry string,
	strict bool,
) (*Port, error) {
	if err := point.Validate(); err != nil {
		return nil, err
	}

	hasCountry := strings.TrimSpace(country) != ""
	hasToCountry := strings.TrimSpace(toCountry) != ""

	// Fast path: O(log N) spherical KD-tree lookup when no filters are active.
	if !onlyTerminals && !hasCountry && !hasToCountry {
		return db.FindNearestPort(point)
	}

	normCountry := ""
	if hasCountry {
		normCountry = normalizeCountry(country)
	}
	normToCountry := ""
	if hasToCountry {
		normToCountry = normalizeCountry(toCountry)
	}

	px, py, pz := toUnitVectorUnchecked(point)

	// Single-pass fast path when strict filtering is requested.
	if strict {
		var best *Port
		bestDistSq := math.Inf(1)
		for _, p := range db.ports {
			if onlyTerminals && !p.IsTerminal() {
				continue
			}
			if hasCountry && !matchesCountry(p, normCountry) {
				continue
			}
			if hasToCountry && !matchesToCountry(p, normToCountry) {
				continue
			}
			dx, dy, dz := toUnitVectorUnchecked(p.Coordinate)
			dx -= px
			dy -= py
			dz -= pz
			if dSq := dx*dx + dy*dy + dz*dz; dSq < bestDistSq {
				bestDistSq = dSq
				best = p
			}
		}
		return best.clone(), nil
	}

	// Non-strict path drops only individual filters that match zero remaining candidates.
	candidates := db.ports
	if onlyTerminals {
		var filtered []*Port
		for _, p := range candidates {
			if p.IsTerminal() {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) > 0 {
			candidates = filtered
		}
	}
	if hasCountry {
		var filtered []*Port
		for _, p := range candidates {
			if matchesCountry(p, normCountry) {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) > 0 {
			candidates = filtered
		}
	}
	if hasToCountry {
		var filtered []*Port
		for _, p := range candidates {
			if matchesToCountry(p, normToCountry) {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) > 0 {
			candidates = filtered
		}
	}
	if len(candidates) == 0 {
		candidates = db.ports
	}

	var best *Port
	bestDistSq := math.Inf(1)
	for _, p := range candidates {
		dx, dy, dz := toUnitVectorUnchecked(p.Coordinate)
		dx -= px
		dy -= py
		dz -= pz
		if dSq := dx*dx + dy*dy + dz*dz; dSq < bestDistSq {
			bestDistSq = dSq
			best = p
		}
	}
	return best.clone(), nil
}

// GetPreferredPorts returns preferred ports for the smallest area containing point,
// or closest area within 2000 km when strictArea is false. top <= 0 returns all.
func (db *PortDatabase) GetPreferredPorts(
	point Coordinate,
	areaFeatures []*AreaFeature,
	top int,
	strictArea bool,
) ([]*Port, error) {
	if len(areaFeatures) == 0 {
		return nil, nil
	}

	var smallest *AreaFeature
	minArea := math.Inf(1)
	for _, a := range areaFeatures {
		if a.Contains(point) && a.area < minArea {
			minArea = a.area
			smallest = a
		}
	}

	if smallest == nil && !strictArea {
		const maxDistanceKm = 2000.0
		closest := math.Inf(1)
		for _, a := range areaFeatures {
			dist, err := a.DistanceToPoint(point)
			if err != nil {
				return nil, err
			}
			if dist <= maxDistanceKm && dist < closest {
				closest = dist
				smallest = a
			}
		}
	}

	if smallest == nil || len(smallest.preferredPorts) == 0 {
		return nil, nil
	}

	var sumShares float64
	for _, pref := range smallest.preferredPorts {
		sumShares += pref.Share
	}
	if math.IsNaN(sumShares) || math.IsInf(sumShares, 0) {
		return nil, argErrorf("Preferred port shares in area '%s' overflow their finite range.", smallest.name)
	}
	divisor := math.Max(sumShares, 1.0)

	result := make([]*Port, 0, len(smallest.preferredPorts))
	for _, pref := range smallest.preferredPorts {
		normShare := pref.Share / divisor
		existing, err := db.candidateNear(pref.PortID, point)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			result = append(result, existing.WithShare(normShare))
			continue
		}
		customCoord, err := pref.TryGetCoordinate()
		if err != nil {
			return nil, err
		}
		if customCoord == nil {
			return nil, argErrorf("Preferred port '%s' in area '%s' is not in the port list and has no x/y in its props.", pref.PortID, smallest.name)
		}
		s := normShare
		result = append(result, &Port{
			PortCode:    pref.PortID,
			Name:        pref.PortID,
			ToCountries: []string{},
			Coordinate:  *customCoord,
			Share:       &s,
		})
	}

	sort.SliceStable(result, func(i, j int) bool {
		var si, sj float64
		if result[i].Share != nil {
			si = *result[i].Share
		}
		if result[j].Share != nil {
			sj = *result[j].Share
		}
		return si > sj
	})

	if top > 0 && top < len(result) {
		result = result[:top]
	}
	return result, nil
}

// GetSelectedPortMatrix computes origin-destination port pairs using parameters.
func (db *PortDatabase) GetSelectedPortMatrix(
	origin, destination Coordinate,
	params *PortParameters,
) ([]PortPair, error) {
	if params == nil {
		params = NewPortParameters()
	}
	areasFrom := params.PortsInAreasFrom
	if areasFrom == nil {
		areasFrom = params.PortsInAreas
	}
	areasTo := params.PortsInAreasTo
	if areasTo == nil {
		areasTo = params.PortsInAreas
	}

	var originPorts []*Port
	if len(areasFrom) > 0 {
		var err error
		originPorts, err = db.GetPreferredPorts(origin, areasFrom, 0, params.StrictArea)
		if err != nil {
			return nil, err
		}
	}
	if len(originPorts) == 0 {
		toCty := ""
		if params.CountryRestricted {
			toCty = params.CountryPod
		}
		closest, err := db.QueryClosestPort(origin, params.OnlyTerminals, params.CountryPol, toCty, params.Strict)
		if err != nil {
			return nil, err
		}
		if closest != nil {
			originPorts = append(originPorts, closest.WithShare(1.0))
		}
	}

	var destPorts []*Port
	if len(areasTo) > 0 {
		var err error
		destPorts, err = db.GetPreferredPorts(destination, areasTo, 0, params.StrictArea)
		if err != nil {
			return nil, err
		}
	}
	if len(destPorts) == 0 {
		closest, err := db.QueryClosestPort(destination, params.OnlyTerminals, params.CountryPod, "", params.Strict)
		if err != nil {
			return nil, err
		}
		if closest != nil {
			destPorts = append(destPorts, closest.WithShare(1.0))
		}
	}

	matrix := make([]PortPair, 0, len(originPorts)*len(destPorts))
	for _, fromP := range originPorts {
		for _, toP := range destPorts {
			matrix = append(matrix, PortPair{Origin: fromP, Dest: toP})
		}
	}
	return matrix, nil
}

func matchesCountry(p *Port, normCountry string) bool {
	if normalizeCountry(p.Country) == normCountry {
		return true
	}
	if len(normCountry) == 2 && len(p.PortCode) >= 2 && strings.EqualFold(p.PortCode[:2], normCountry) {
		return true
	}
	return false
}

func matchesToCountry(p *Port, normToCountry string) bool {
	for _, tc := range p.ToCountries {
		if normalizeCountry(tc) == normToCountry {
			return true
		}
	}
	return false
}

func normalizeCountry(country string) string {
	var b strings.Builder
	b.Grow(len(country))
	for _, r := range country {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			if r >= 'a' && r <= 'z' {
				r -= 32
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}
