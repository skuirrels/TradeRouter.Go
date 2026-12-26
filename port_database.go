package traderouter

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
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
	keys        []portKey // parallel to ports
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
	keys := make([]portKey, len(ports))
	vecs := make([]unitVec3, len(ports))
	normalized := make(map[string]string) // the same few hundred names repeat across ports
	normalize := func(country string) string {
		n, ok := normalized[country]
		if !ok {
			n = normalizeCountry(country)
			normalized[country] = n
		}
		return n
	}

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
		x, y, z := toUnitVectorUnchecked(p.Coordinate)
		vecs[i] = unitVec3{x: x, y: y, z: z}
		keys[i] = portKey{vec: vecs[i], country: normalize(p.Country), toCountries: make([]string, len(p.ToCountries))}
		for j, c := range p.ToCountries {
			keys[i].toCountries[j] = normalize(c)
		}
		if p.PortCode != "" {
			key := strings.ToUpper(p.PortCode)
			byCode[key] = append(byCode[key], p)
		}
	}

	return &PortDatabase{
		ports:       list,
		keys:        keys,
		portsByCode: byCode,
		kdTree:      newKDTreeWithVecs(treeItems, vecs),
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

	want := portFilter{terminals: onlyTerminals}
	if strings.TrimSpace(country) != "" {
		want.byCountry, want.country = true, normalizeCountry(country)
	}
	if strings.TrimSpace(toCountry) != "" {
		want.byToCountry, want.toCountry = true, normalizeCountry(toCountry)
	}

	// Fast path: O(log N) spherical KD-tree lookup when no filters are active.
	if want == (portFilter{}) {
		return db.FindNearestPort(point)
	}
	if !strict {
		want = db.relax(want)
	}

	px, py, pz := toUnitVectorUnchecked(point)
	best := -1
	bestDistSq := math.Inf(1)
	for i := range db.keys {
		if !db.matches(i, &want) {
			continue
		}
		v := &db.keys[i].vec
		dx, dy, dz := v.x-px, v.y-py, v.z-pz
		if dSq := dx*dx + dy*dy + dz*dz; dSq < bestDistSq {
			bestDistSq = dSq
			best = i
		}
	}
	if best < 0 {
		return nil, nil
	}
	return db.ports[best].clone(), nil
}

// portKey holds the values QueryClosestPort compares, computed once per port.
type portKey struct {
	vec         unitVec3
	country     string
	toCountries []string
}

// portFilter selects ports. Countries are normalized; an inactive filter matches every port.
type portFilter struct {
	terminals              bool
	byCountry, byToCountry bool
	country, toCountry     string
}

func (db *PortDatabase) matches(i int, f *portFilter) bool {
	p, key := db.ports[i], &db.keys[i]
	if f.terminals && !p.IsTerminal() {
		return false
	}
	if f.byCountry && key.country != f.country &&
		!(len(f.country) == 2 && len(p.PortCode) >= 2 && strings.EqualFold(p.PortCode[:2], f.country)) {
		return false
	}
	return !f.byToCountry || slices.Contains(key.toCountries, f.toCountry)
}

// relax applies the filters in turn and drops each one that would leave no port.
func (db *PortDatabase) relax(want portFilter) portFilter {
	var kept portFilter
	keepIfAnyMatch := func(next portFilter) {
		for i := range db.ports {
			if db.matches(i, &next) {
				kept = next
				return
			}
		}
	}
	if want.terminals {
		next := kept
		next.terminals = true
		keepIfAnyMatch(next)
	}
	if want.byCountry {
		next := kept
		next.byCountry, next.country = true, want.country
		keepIfAnyMatch(next)
	}
	if want.byToCountry {
		next := kept
		next.byToCountry, next.toCountry = true, want.toCountry
		keepIfAnyMatch(next)
	}
	return kept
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

// normalizeCountry upper-cases country and keeps only its letters and digits, in any script.
func normalizeCountry(country string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, country)
}
