package traderouter

import (
	"encoding/json"
	"math"
)

// Geometry is an RFC 7946 LineString or MultiLineString route geometry.
type Geometry interface {
	Type() string
	Positions() [][2]float64
	json.Marshaler
}

// LineString represents a GeoJSON LineString geometry.
type LineString struct {
	Coordinates [][2]float64
}

// Type returns "LineString".
func (l *LineString) Type() string { return "LineString" }

// Positions returns all [lon, lat] coordinates in traversal order.
func (l *LineString) Positions() [][2]float64 {
	if l == nil {
		return nil
	}
	return l.Coordinates
}

// MarshalJSON encodes LineString as {"type":"LineString","coordinates":...}.
func (l *LineString) MarshalJSON() ([]byte, error) {
	type wire struct {
		Type        string       `json:"type"`
		Coordinates [][2]float64 `json:"coordinates"`
	}
	if l == nil {
		return []byte("null"), nil
	}
	return json.Marshal(wire{
		Type:        "LineString",
		Coordinates: l.Coordinates,
	})
}

// LineStringFromCoordinates builds a LineString directly from coordinates without antimeridian splitting.
func LineStringFromCoordinates(coords []Coordinate) *LineString {
	out := make([][2]float64, len(coords))
	for i, c := range coords {
		out[i] = [2]float64{c.Longitude, c.Latitude}
	}
	return &LineString{Coordinates: out}
}

// MultiLineString represents a GeoJSON MultiLineString used when a route crosses the antimeridian.
type MultiLineString struct {
	Coordinates [][][2]float64
}

// Type returns "MultiLineString".
func (m *MultiLineString) Type() string { return "MultiLineString" }

// Positions returns all positions flattened across antimeridian-split segments.
func (m *MultiLineString) Positions() [][2]float64 {
	if m == nil {
		return nil
	}
	total := 0
	for _, seg := range m.Coordinates {
		total += len(seg)
	}
	out := make([][2]float64, 0, total)
	for _, seg := range m.Coordinates {
		out = append(out, seg...)
	}
	return out
}

// MarshalJSON encodes MultiLineString as {"type":"MultiLineString","coordinates":...}.
func (m *MultiLineString) MarshalJSON() ([]byte, error) {
	type wire struct {
		Type        string         `json:"type"`
		Coordinates [][][2]float64 `json:"coordinates"`
	}
	if m == nil {
		return []byte("null"), nil
	}
	return json.Marshal(wire{
		Type:        "MultiLineString",
		Coordinates: m.Coordinates,
	})
}

// GeometryFromCoordinates builds an RFC 7946 LineString or MultiLineString, splitting
// segments at the antimeridian (±180°) when necessary. Returns (nil, nil) for empty input.
func GeometryFromCoordinates(coords []Coordinate) (Geometry, error) {
	if len(coords) == 0 {
		return nil, nil
	}
	if len(coords) < 2 {
		return nil, argErrorf("a route geometry requires at least two positions")
	}

	prev := coords[0]
	prevPos, err := toPosition(prev)
	if err != nil {
		return nil, err
	}

	var segments [][][2]float64
	current := make([][2]float64, 1, len(coords))
	current[0] = prevPos

	for i := 1; i < len(coords); i++ {
		next := coords[i]
		nextPos, err := toPosition(next)
		if err != nil {
			return nil, err
		}

		lonDelta := nextPos[0] - prevPos[0]
		if math.Abs(math.Abs(lonDelta)-360.0) < 1e-12 {
			current = append(current, [2]float64{prevPos[0], nextPos[1]})
			prev = next
			prevPos = nextPos
			continue
		}

		if math.Abs(lonDelta) > 180.0 {
			eastbound := lonDelta < 0.0
			boundary := -180.0
			adjNextLon := nextPos[0] - 360.0
			if eastbound {
				boundary = 180.0
				adjNextLon = nextPos[0] + 360.0
			}
			ratio := (boundary - prevPos[0]) / (adjNextLon - prevPos[0])
			lat := prev.Latitude + ratio*(next.Latitude-prev.Latitude)

			if current[len(current)-1] != [2]float64{boundary, lat} {
				current = append(current, [2]float64{boundary, lat})
			}
			if len(current) >= 2 {
				segments = append(segments, current)
			}

			current = make([][2]float64, 1, len(coords)-i+1)
			current[0] = [2]float64{-boundary, lat}
			if current[0] != nextPos {
				current = append(current, nextPos)
			}
		} else {
			if current[len(current)-1] != nextPos || (len(coords) == 2 && i == 1) {
				current = append(current, nextPos)
			}
		}
		prev = next
		prevPos = nextPos
	}

	if segments == nil {
		if len(current) < 2 {
			return nil, argErrorf("a route geometry requires at least two distinct positions")
		}
		return &LineString{Coordinates: current}, nil
	}
	if len(current) >= 2 {
		segments = append(segments, current)
	}
	if len(segments) == 0 {
		return nil, argErrorf("a route geometry requires at least two distinct positions")
	}
	if len(segments) == 1 {
		return &LineString{Coordinates: segments[0]}, nil
	}
	return &MultiLineString{Coordinates: segments}, nil
}

func toPosition(c Coordinate) ([2]float64, error) {
	if err := c.Validate(); err != nil {
		return [2]float64{}, err
	}
	lon := c.WithNormalizedLongitude().Longitude
	if lon == -180.0 && c.Longitude > 0.0 {
		lon = 180.0
	}
	return [2]float64{lon, c.Latitude}, nil
}

// UnmarshalGeometry decodes a GeoJSON LineString or MultiLineString object.
func UnmarshalGeometry(data []byte) (Geometry, error) {
	var raw struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if string(data) == "null" {
		return nil, nil
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	switch raw.Type {
	case "LineString":
		var line []wirePosition
		if err := json.Unmarshal(raw.Coordinates, &line); err != nil {
			return nil, err
		}
		return &LineString{Coordinates: positionsFromWire(line)}, nil
	case "MultiLineString":
		var lines [][]wirePosition
		if err := json.Unmarshal(raw.Coordinates, &lines); err != nil {
			return nil, err
		}
		if lines == nil {
			return &MultiLineString{}, nil
		}
		coords := make([][][2]float64, len(lines))
		for i, line := range lines {
			coords[i] = positionsFromWire(line)
		}
		return &MultiLineString{Coordinates: coords}, nil
	default:
		return nil, dataErrorf("Unsupported route geometry type '%s'.", raw.Type)
	}
}

// wirePosition decodes one GeoJSON position. Decoding straight into [2]float64 would silently fill
// a missing or null number with zero. Numbers after the first two, such as altitude, are ignored.
type wirePosition [2]float64

func (p *wirePosition) UnmarshalJSON(data []byte) error {
	var values []*float64
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	if len(values) < 2 || values[0] == nil || values[1] == nil {
		return dataErrorf("a GeoJSON position needs a longitude and a latitude, got %s", data)
	}
	p[0], p[1] = *values[0], *values[1]
	return nil
}

func positionsFromWire(line []wirePosition) [][2]float64 {
	if line == nil {
		return nil
	}
	out := make([][2]float64, len(line))
	for i, p := range line {
		out[i] = p
	}
	return out
}

// Feature represents a GeoJSON Feature containing route geometry and properties.
type Feature struct {
	Geometry   Geometry
	Properties RouteProperties
}

// MarshalJSON encodes Feature with "type":"Feature", explicit "geometry" (null when nil), and "properties".
func (f Feature) MarshalJSON() ([]byte, error) {
	type wire struct {
		Type       string          `json:"type"`
		Geometry   Geometry        `json:"geometry"`
		Properties RouteProperties `json:"properties"`
	}
	return json.Marshal(wire{
		Type:       "Feature",
		Geometry:   f.Geometry,
		Properties: f.Properties,
	})
}

// UnmarshalJSON decodes a GeoJSON Feature written by MarshalJSON.
func (f *Feature) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var wire struct {
		Type       string          `json:"type"`
		Geometry   json.RawMessage `json:"geometry"`
		Properties RouteProperties `json:"properties"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Type != "Feature" {
		return dataErrorf("Expected GeoJSON type 'Feature', got '%s'.", wire.Type)
	}
	var geometry Geometry
	if wire.Geometry != nil {
		var err error
		if geometry, err = UnmarshalGeometry(wire.Geometry); err != nil {
			return err
		}
	}
	*f = Feature{Geometry: geometry, Properties: wire.Properties}
	return nil
}

// ToJSON serializes the feature to a compact or indented GeoJSON string.
func (f Feature) ToJSON(indented bool) (string, error) {
	return marshalGeoJSON(f, indented)
}

// RouteProperties holds properties emitted on a calculated route GeoJSON Feature.
// Nullable scalar fields use pointers so zero values serialize when set and omit when nil.
// Slice pointers (*[]string, *[]SeaAreaTraversal) emit [] when non-nil empty and omit when nil.
type RouteProperties struct {
	Length                       float64             `json:"length"`
	Units                        string              `json:"units"`
	DurationHours                float64             `json:"duration_hours"`
	DistanceBasis                *string             `json:"distance_basis,omitempty"`
	StraightLineLength           *float64            `json:"straight_line_length,omitempty"`
	DistanceSource               *string             `json:"distance_source,omitempty"`
	RoutingProfile               *string             `json:"routing_profile,omitempty"`
	RoutingDataVersion           *string             `json:"routing_data_version,omitempty"`
	DurationBasis                *string             `json:"duration_basis,omitempty"`
	GeometryBasis                *string             `json:"geometry_basis,omitempty"`
	DistanceWarning              *string             `json:"distance_warning,omitempty"`
	LocationWarning              *string             `json:"location_warning,omitempty"`
	PortOrigin                   *Port               `json:"port_origin,omitempty"`
	PortDest                     *Port               `json:"port_dest,omitempty"`
	TraversedPassages            *[]string           `json:"traversed_passages,omitempty"`
	TraversedSeaAreas            *[]SeaAreaTraversal `json:"traversed_sea_areas,omitempty"`
	Railroads                    *[]string           `json:"railroads,omitempty"`
	Leg                          *int                `json:"leg,omitempty"`
	Mode                         *string             `json:"mode,omitempty"`
	Kind                         *string             `json:"kind,omitempty"`
	Run                          *string             `json:"run,omitempty"`
	From                         *string             `json:"from,omitempty"`
	To                           *string             `json:"to,omitempty"`
	PortHours                    *float64            `json:"port_hours,omitempty"`
	OperationalAllowanceHours    *float64            `json:"operational_allowance_hours,omitempty"`
	OperationalAllowanceFraction *float64            `json:"operational_allowance_fraction,omitempty"`
	OperationalAllowanceCorridor *string             `json:"operational_allowance_corridor,omitempty"`
	ConnectionHours              *float64            `json:"connection_hours,omitempty"`
	RailTerminalHours            *float64            `json:"rail_terminal_hours,omitempty"`
	RailInterchanges             *int                `json:"rail_interchanges,omitempty"`
	RailInterchangeHours         *float64            `json:"rail_interchange_hours,omitempty"`
	BorderCrossings              *int                `json:"border_crossings,omitempty"`
	BorderHours                  *float64            `json:"border_hours,omitempty"`
	TransitHours                 *float64            `json:"transit_hours,omitempty"`
	Co2eGramsPerTonneKm          *float64            `json:"co2e_g_per_tonne_km,omitempty"`
	Co2eKgPerTonne               *float64            `json:"co2e_kg_per_tonne,omitempty"`
	Co2eGramsPerTeuKm            *float64            `json:"co2e_g_per_teu_km,omitempty"`
	Co2eKg                       *float64            `json:"co2e_kg,omitempty"`
	Co2eBasis                    *string             `json:"co2e_basis,omitempty"`
	CargoKg                      *float64            `json:"cargo_kg,omitempty"`
	CargoTeu                     *float64            `json:"cargo_teu,omitempty"`
	AirService                   *string             `json:"air_service,omitempty"`

	// Non-serialized internal metadata.
	distanceFallback        bool
	originNetworkAccessKm   float64
	destNetworkAccessKm     float64
	networkAccessSingleNode bool
}

// FeatureCollection represents a GeoJSON FeatureCollection for multi-leg movements.
type FeatureCollection struct {
	Features   []*Feature
	Properties *MovementProperties
}

// MarshalJSON encodes FeatureCollection with "type":"FeatureCollection".
func (fc FeatureCollection) MarshalJSON() ([]byte, error) {
	type wire struct {
		Type       string              `json:"type"`
		Features   []*Feature          `json:"features"`
		Properties *MovementProperties `json:"properties,omitempty"`
	}
	features := fc.Features
	if features == nil {
		features = []*Feature{}
	}
	return json.Marshal(wire{
		Type:       "FeatureCollection",
		Features:   features,
		Properties: fc.Properties,
	})
}

// UnmarshalJSON decodes a GeoJSON FeatureCollection written by MarshalJSON.
func (fc *FeatureCollection) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var wire struct {
		Type       string              `json:"type"`
		Features   []*Feature          `json:"features"`
		Properties *MovementProperties `json:"properties"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if wire.Type != "FeatureCollection" {
		return dataErrorf("Expected GeoJSON type 'FeatureCollection', got '%s'.", wire.Type)
	}
	*fc = FeatureCollection{Features: wire.Features, Properties: wire.Properties}
	return nil
}

// ToJSON serializes the collection to a compact or indented GeoJSON string.
func (fc FeatureCollection) ToJSON(indented bool) (string, error) {
	return marshalGeoJSON(fc, indented)
}

// MovementProperties holds aggregate totals for a multi-leg movement.
type MovementProperties struct {
	TotalLength                    float64  `json:"total_length"`
	Units                          string   `json:"units"`
	TotalDurationHours             float64  `json:"total_duration_hours"`
	TotalPortHours                 float64  `json:"total_port_hours"`
	TotalOperationalAllowanceHours float64  `json:"total_operational_allowance_hours"`
	TotalConnectionHours           float64  `json:"total_connection_hours"`
	TotalRailTerminalHours         float64  `json:"total_rail_terminal_hours"`
	TotalRailInterchangeHours      float64  `json:"total_rail_interchange_hours"`
	TotalBorderHours               float64  `json:"total_border_hours"`
	TotalTransitHours              float64  `json:"total_transit_hours"`
	LegCount                       int      `json:"legs"`
	TotalCo2eKgPerTonne            float64  `json:"total_co2e_kg_per_tonne"`
	CargoTonnes                    *float64 `json:"cargo_tonnes,omitempty"`
	CargoTeu                       *float64 `json:"cargo_teu,omitempty"`
	TotalCo2eKg                    *float64 `json:"total_co2e_kg,omitempty"`
}

func marshalGeoJSON(v any, indented bool) (string, error) {
	var (
		b   []byte
		err error
	)
	if indented {
		b, err = json.MarshalIndent(v, "", "  ")
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func ptr[T any](v T) *T { return &v }
