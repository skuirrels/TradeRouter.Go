package traderouter

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"testing"
)

var b1AirportWordRegex = regexp.MustCompile(`(?i)\b(apt|airport)\b`)

func TestReadme_PortCodeRoute_AcceptsOptionsWithoutCoordinateFallback(t *testing.T) {
	opts := NewOptions()
	opts.AddRestrictions(PassageSuez)
	opts.ReturnPassages = true

	route, err := CalculateByCode("AEJEA", "AGSJO", opts)
	if err != nil {
		t.Fatalf("CalculateByCode error: %v", err)
	}

	if route.Properties.PortOrigin == nil || route.Properties.PortOrigin.PortCode != "AEJEA" {
		t.Fatalf("PortOrigin = %+v, want AEJEA", route.Properties.PortOrigin)
	}
	if route.Properties.PortDest == nil || route.Properties.PortDest.PortCode != "AGSJS" {
		t.Fatalf("PortDest = %+v, want AGSJS", route.Properties.PortDest)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("TraversedPassages is nil")
	}
	passages := *route.Properties.TraversedPassages
	if !slices.Contains(passages, PassageOrmuz) {
		t.Fatalf("expected %q in TraversedPassages, got %v", PassageOrmuz, passages)
	}
	if !slices.Contains(passages, PassageSouthAfrica) {
		t.Fatalf("expected %q in TraversedPassages, got %v", PassageSouthAfrica, passages)
	}
	if slices.Contains(passages, PassageSuez) {
		t.Fatalf("expected %q NOT in TraversedPassages, got %v", PassageSuez, passages)
	}
}

func TestPortCodeRoute_OfficialUnLocodeResolvesThroughItsAlias(t *testing.T) {
	cases := []struct {
		officialCode string
		portListCode string
	}{
		{"AGSJO", "AGSJS"}, // Saint John's, Antigua
		{"JOAQJ", "JOAQB"}, // Aqaba
		{"CNNBO", "CNNGB"}, // Ningbo, filed by the port list under the airport's code
		{"CNTNG", "CNTSN"}, // Tianjin Pt
	}

	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("Ports() error: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.officialCode+"_to_"+tc.portListCode, func(t *testing.T) {
			existing, err := ports.GetByCode(tc.officialCode)
			if err != nil {
				t.Fatalf("GetByCode(%q) error: %v", tc.officialCode, err)
			}
			if existing != nil {
				t.Fatalf("the port list holds %s under another code, expected nil", tc.officialCode)
			}

			viaAlias, err := CalculateByCode("AEJEA", tc.officialCode, nil)
			if err != nil {
				t.Fatalf("CalculateByCode(viaAlias %s) error: %v", tc.officialCode, err)
			}
			direct, err := CalculateByCode("AEJEA", tc.portListCode, nil)
			if err != nil {
				t.Fatalf("CalculateByCode(direct %s) error: %v", tc.portListCode, err)
			}

			if viaAlias.Properties.PortDest == nil || viaAlias.Properties.PortDest.PortCode != tc.portListCode {
				t.Fatalf("PortDest = %+v, want %s", viaAlias.Properties.PortDest, tc.portListCode)
			}
			if viaAlias.Properties.Length != direct.Properties.Length {
				t.Fatalf("Length = %v, want %v", viaAlias.Properties.Length, direct.Properties.Length)
			}
		})
	}
}

func TestPortCodeAliases_EachNameAnOfficialSeaPortAndOneUnambiguousPortRecord(t *testing.T) {
	aliases, err := LoadPortCodeAliases()
	if err != nil {
		t.Fatalf("LoadPortCodeAliases error: %v", err)
	}
	if len(aliases) <= 50 {
		t.Fatalf("expected > 50 aliases, got %d", len(aliases))
	}

	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("Ports() error: %v", err)
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes() error: %v", err)
	}

	for code, portCode := range aliases {
		cands, err := ports.GetByCodeCandidates(code)
		if err != nil {
			t.Fatalf("GetByCodeCandidates(%s) error: %v", code, err)
		}
		if len(cands) != 0 {
			t.Fatalf("%s must not shadow a port-list record", code)
		}
		u := unLocodes.GetByCode(code)
		if u == nil || !u.IsSeaPort() {
			t.Fatalf("%s must be a UN/LOCODE sea port", code)
		}
		// The port-list code is aliased because UN/LOCODE lacks it, or files it as a named airport, which the
		// resolver places at the airport.
		listed := unLocodes.GetByCode(portCode)
		if listed != nil {
			if listed.Functions&FuncAirport == 0 {
				t.Fatalf("%s must be absent from UN/LOCODE or an airport", portCode)
			}
			if listed.IsSeaPort() {
				t.Fatalf("%s must not be a UN/LOCODE sea port", portCode)
			}
			if !b1AirportWordRegex.MatchString(listed.Name) {
				t.Fatalf("%s must be a named airport, got %q", portCode, listed.Name)
			}
		}
		targetCands, err := ports.GetByCodeCandidates(portCode)
		if err != nil {
			t.Fatalf("GetByCodeCandidates(%s) error: %v", portCode, err)
		}
		if len(targetCands) != 1 {
			t.Fatalf("%s must map to one %s record, got %d", code, portCode, len(targetCands))
		}
	}
}

func TestPortCodeRoute_UnknownCodeStillThrows(t *testing.T) {
	_, err := CalculateByCode("AEJEA", "XXZZZ", nil)
	assertErrIs(t, err, ErrInvalidArgument, "XXZZZ")
	assertErrIs(t, err, ErrInvalidArgument, "not found")
}

func TestMarseilleToCapeTown_NoAppend_ShouldMatchExpectedLength(t *testing.T) {
	origin := Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	dest := Coordinate{Longitude: 18.366667, Latitude: -33.916667}

	opts := NewOptions()
	opts.AppendOriginDestination = false
	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	if route.Properties.Units != "km" {
		t.Fatalf("Units = %q, want \"km\"", route.Properties.Units)
	}
	almostEqual(t, route.Properties.Length, 10986.505, 1.0, "Marseille-CapeTown no append")
	line, ok := route.Geometry.(*LineString)
	if !ok {
		t.Fatalf("expected *LineString, got %T", route.Geometry)
	}
	if len(line.Coordinates) != 59 {
		t.Fatalf("Coordinates count = %d, want 59", len(line.Coordinates))
	}

	// A* algorithm should yield identical route length
	optsAStar := NewOptions()
	optsAStar.AppendOriginDestination = false
	optsAStar.Algorithm = "astar"
	routeAStar, err := Calculate(origin, dest, optsAStar)
	if err != nil {
		t.Fatalf("Calculate(astar) error: %v", err)
	}
	almostEqual(t, routeAStar.Properties.Length, route.Properties.Length, 1e-3, "A* vs Dijkstra")
}

func TestMarseilleToCapeTown_AppendOrigDest_ShouldMatchExpectedLength(t *testing.T) {
	origin := Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	dest := Coordinate{Longitude: 18.366667, Latitude: -33.916667}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	almostEqual(t, route.Properties.Length, 10996.763, 1.0, "Marseille-CapeTown append")
	line, ok := route.Geometry.(*LineString)
	if !ok {
		t.Fatalf("expected *LineString, got %T", route.Geometry)
	}
	if len(line.Coordinates) != 61 {
		t.Fatalf("Coordinates count = %d, want 61", len(line.Coordinates))
	}

	// First coord must be origin and last must be dest
	almostEqual(t, line.Coordinates[0][0], origin.Longitude, 1e-5, "first lon")
	almostEqual(t, line.Coordinates[0][1], origin.Latitude, 1e-5, "first lat")
	almostEqual(t, line.Coordinates[len(line.Coordinates)-1][0], dest.Longitude, 1e-5, "last lon")
	almostEqual(t, line.Coordinates[len(line.Coordinates)-1][1], dest.Latitude, 1e-5, "last lat")
}

func TestMarseilleToCapeTown_UnitConversions_ShouldMatchExpectedOutputs(t *testing.T) {
	origin := Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	dest := Coordinate{Longitude: 18.366667, Latitude: -33.916667}

	optsMiles := NewOptions()
	optsMiles.Units = UnitMiles
	optsMiles.AppendOriginDestination = false
	routeMiles, err := Calculate(origin, dest, optsMiles)
	if err != nil {
		t.Fatalf("Calculate(mi) error: %v", err)
	}
	if routeMiles.Properties.Units != "mi" {
		t.Fatalf("Units = %q, want \"mi\"", routeMiles.Properties.Units)
	}
	almostEqual(t, routeMiles.Properties.Length, 6826.70, 1.0, "miles length")
	almostEqual(t, routeMiles.Properties.DurationHours, 370.77, 0.5, "miles duration")

	optsNaut := NewOptions()
	optsNaut.Units = UnitNauticalMiles
	optsNaut.AppendOriginDestination = false
	routeNaut, err := Calculate(origin, dest, optsNaut)
	if err != nil {
		t.Fatalf("Calculate(naut) error: %v", err)
	}
	if routeNaut.Properties.Units != "naut" {
		t.Fatalf("Units = %q, want \"naut\"", routeNaut.Properties.Units)
	}
	almostEqual(t, routeNaut.Properties.Length, 5932.24, 1.0, "naut length")
	almostEqual(t, routeNaut.Properties.DurationHours, 370.77, 0.5, "naut duration")
}

func TestShanghaiToRotterdam_MajorCommercialRoute_ShouldMatchExpectedLength(t *testing.T) {
	shanghai := Coordinate{Longitude: 121.47, Latitude: 31.23}
	rotterdam := Coordinate{Longitude: 4.48, Latitude: 51.92}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	route, err := Calculate(shanghai, rotterdam, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	almostEqual(t, route.Properties.Length, 19646.929, 2.0, "Shanghai-Rotterdam")
	line, ok := route.Geometry.(*LineString)
	if !ok {
		t.Fatalf("expected *LineString, got %T", route.Geometry)
	}
	if len(line.Coordinates) != 159 {
		t.Fatalf("Coordinates count = %d, want 159", len(line.Coordinates))
	}
}

func TestTransPacific_YokohamaToLosAngeles_CrossesAntimeridianCorrectly(t *testing.T) {
	yokohama := Coordinate{Longitude: 139.64, Latitude: 35.44}
	losAngeles := Coordinate{Longitude: -118.24, Latitude: 33.74}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	route, err := Calculate(yokohama, losAngeles, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	almostEqual(t, route.Properties.Length, 9126.579, 2.0, "Yokohama-LA")
	multiLine, ok := route.Geometry.(*MultiLineString)
	if !ok {
		t.Fatalf("expected *MultiLineString, got %T", route.Geometry)
	}
	if len(multiLine.Coordinates) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(multiLine.Coordinates))
	}

	for _, segment := range multiLine.Coordinates {
		if len(segment) < 2 {
			t.Fatalf("expected segment length >= 2, got %d", len(segment))
		}
		for _, position := range segment {
			if position[0] < -180.0 || position[0] > 180.0 {
				t.Fatalf("longitude out of RFC 7946 bounds [-180, 180]: %v", position[0])
			}
		}
		for i := 0; i < len(segment)-1; i++ {
			diff := math.Abs(segment[i+1][0] - segment[i][0])
			if diff > 180.0 {
				t.Fatalf("each RFC 7946 line segment stays on one side of the antimeridian: diff=%v", diff)
			}
		}
	}

	rawJSON, err := route.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	geom := doc["geometry"].(map[string]any)
	if geom["type"] != "MultiLineString" {
		t.Fatalf("geometry.type = %v, want \"MultiLineString\"", geom["type"])
	}
}

func TestGeoJsonFeature_SerializationAndDeserialization_IsValidGeoJson(t *testing.T) {
	origin := Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	dest := Coordinate{Longitude: 18.366667, Latitude: -33.916667}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	rawJSON, err := route.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	if len(rawJSON) == 0 {
		t.Fatalf("expected non-empty JSON")
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	if root["type"] != "Feature" {
		t.Fatalf("type = %v, want \"Feature\"", root["type"])
	}
	geom := root["geometry"].(map[string]any)
	if geom["type"] != "LineString" {
		t.Fatalf("geometry.type = %v, want \"LineString\"", geom["type"])
	}
	coords := geom["coordinates"].([]any)
	if len(coords) != 61 {
		t.Fatalf("geometry.coordinates length = %d, want 61", len(coords))
	}
	props := root["properties"].(map[string]any)
	if props["units"] != "km" {
		t.Fatalf("properties.units = %v, want \"km\"", props["units"])
	}
	almostEqual(t, props["length"].(float64), 10996.763, 1.0, "JSON properties.length")
}

func TestAStarMatchesDijkstraAcrossMaritimeNetwork(t *testing.T) {
	graph, err := DefaultEngine().Graph()
	if err != nil {
		t.Fatal(err)
	}
	n := graph.NodeCount()
	restrictionSets := []struct {
		name string
		set  map[string]struct{}
	}{
		{"default", map[string]struct{}{PassageNorthwest: {}}},
		{"no_suez_panama", map[string]struct{}{PassageNorthwest: {}, PassageSuez: {}, PassagePanama: {}}},
	}

	// Deterministic LCG over node IDs to test 50 diverse pairs without external imports.
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int((seed >> 33) % uint64(n))
	}

	for i := 0; i < 50; i++ {
		src, dst := next(), next()
		for _, rs := range restrictionSets {
			dDist, _, err := BidirectionalDijkstraFindPath(graph, src, dst, rs.set)
			if err != nil {
				t.Fatalf("pair %d (%s) dijkstra: %v", i, rs.name, err)
			}
			aDist, _, err := AStarFindPath(graph, src, dst, rs.set)
			if err != nil {
				t.Fatalf("pair %d (%s) astar: %v", i, rs.name, err)
			}
			if math.IsInf(dDist, 1) || math.IsInf(aDist, 1) {
				if !math.IsInf(dDist, 1) || !math.IsInf(aDist, 1) {
					t.Fatalf("pair %d (%d->%d, %s): reachability mismatch dijkstra=%v astar=%v", i, src, dst, rs.name, dDist, aDist)
				}
				continue
			}
			if math.Abs(aDist-dDist) > 1e-9 {
				t.Fatalf("pair %d (%d->%d, %s): dijkstra=%.9f astar=%.9f (diff=%.9g)", i, src, dst, rs.name, dDist, aDist, aDist-dDist)
			}
		}
	}
}
