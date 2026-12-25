package traderouter

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestDirectedGraph_BidirectionalDijkstra_UsesIncomingEdgesForBackwardSearch(t *testing.T) {
	graph := NewMaritimeGraph()
	a, err := graph.AddNode(Coordinate{Longitude: 0, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	b, err := graph.AddNode(Coordinate{Longitude: 1, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	c, err := graph.AddNode(Coordinate{Longitude: 2, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.AddDirectedEdge(a, b, 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := graph.AddDirectedEdge(b, c, 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := graph.BuildIndex(); err != nil {
		t.Fatal(err)
	}

	lengthKm, path, err := graph.ShortestPath(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 2, Latitude: 0}, nil, "")
	if err != nil {
		t.Fatalf("ShortestPath error: %v", err)
	}
	if lengthKm != 2 {
		t.Fatalf("LengthKm = %v, want 2", lengthKm)
	}
	wantPath := []Coordinate{
		{Longitude: 0, Latitude: 0},
		{Longitude: 1, Latitude: 0},
		{Longitude: 2, Latitude: 0},
	}
	if !reflect.DeepEqual(path, wantPath) {
		t.Fatalf("Path = %+v, want %+v", path, wantPath)
	}
}

func TestAStar_CustomWeights_RemainsOptimalWhenWeightsAreBelowGeodesicDistance(t *testing.T) {
	graph := NewMaritimeGraph()
	a, err := graph.AddNode(Coordinate{Longitude: 0, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	b, err := graph.AddNode(Coordinate{Longitude: 0, Latitude: 10})
	if err != nil {
		t.Fatal(err)
	}
	c, err := graph.AddNode(Coordinate{Longitude: 2, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.AddDirectedEdge(a, c, 10, ""); err != nil {
		t.Fatal(err)
	}
	if err := graph.AddDirectedEdge(a, b, 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := graph.AddDirectedEdge(b, c, 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := graph.BuildIndex(); err != nil {
		t.Fatal(err)
	}

	dijkstraLen, _, err := graph.ShortestPath(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 2, Latitude: 0}, nil, "dijkstra")
	if err != nil {
		t.Fatalf("dijkstra error: %v", err)
	}
	astarLen, _, err := graph.ShortestPath(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 2, Latitude: 0}, nil, "astar")
	if err != nil {
		t.Fatalf("astar error: %v", err)
	}

	if astarLen != 2 {
		t.Fatalf("astar LengthKm = %v, want 2", astarLen)
	}
	if astarLen != dijkstraLen {
		t.Fatalf("astar LengthKm = %v, dijkstra = %v", astarLen, dijkstraLen)
	}
}

func TestIndexedGraph_IsFrozenAgainstMutation(t *testing.T) {
	graph := NewMaritimeGraph()
	if _, err := graph.AddNode(Coordinate{Longitude: 0, Latitude: 0}); err != nil {
		t.Fatal(err)
	}
	if err := graph.BuildIndex(); err != nil {
		t.Fatal(err)
	}

	if !graph.IsReadOnly() {
		t.Fatalf("expected IsReadOnly() == true")
	}
	_, err := graph.AddNode(Coordinate{Longitude: 1, Latitude: 1})
	assertErrIs(t, err, ErrInvalidOperation, "read-only")
}

func TestPortDatabase_DuplicateCodeRequiresExplicitDisambiguation(t *testing.T) {
	west := newTestPort("XXABC", "West", "XX", -120, 0, 0)
	east := newTestPort("XXABC", "East", "XX", 120, 0, 0)
	database, err := NewPortDatabase([]*Port{west, east})
	if err != nil {
		t.Fatalf("NewPortDatabase error: %v", err)
	}

	candidates, err := database.GetByCodeCandidates("xxabc")
	if err != nil {
		t.Fatalf("GetByCodeCandidates error: %v", err)
	}
	if len(candidates) != 2 || !reflect.DeepEqual(candidates, []*Port{west, east}) {
		t.Fatalf("GetByCodeCandidates = %+v, want [west, east]", candidates)
	}

	_, err = database.GetByCode("XXABC")
	assertErrIs(t, err, ErrInvalidOperation, "ambiguous")
	assertErrIs(t, err, ErrInvalidOperation, "GetByCodeNear(code, near)")

	got, err := database.GetByCodeNear("XXABC", Coordinate{Longitude: 121, Latitude: 0})
	if err != nil {
		t.Fatalf("GetByCodeNear error: %v", err)
	}
	if !reflect.DeepEqual(got, east) {
		t.Fatalf("GetByCodeNear returned %+v, want east", got)
	}
}

func TestPortCountryFilter_NormalizesSpacesAndUnderscores(t *testing.T) {
	database, err := NewPortDatabase([]*Port{
		newTestPort("USAAA", "US", "United_states", 0, 0, 0),
		newTestPort("GBAAA", "GB", "United Kingdom", 10, 0, 0),
	})
	if err != nil {
		t.Fatalf("NewPortDatabase error: %v", err)
	}

	closest, err := database.QueryClosestPort(Coordinate{Longitude: 9, Latitude: 0}, false, "United States", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort error: %v", err)
	}
	if closest == nil || closest.PortCode != "USAAA" {
		t.Fatalf("QueryClosestPort = %+v, want USAAA", closest)
	}
}

func TestDatelinePolygon_ContainsDatelineButNotGreenwich(t *testing.T) {
	area, err := NewAreaFeature([]Coordinate{
		{Longitude: 170, Latitude: -10},
		{Longitude: -170, Latitude: -10},
		{Longitude: -170, Latitude: 10},
		{Longitude: 170, Latitude: 10},
	}, "date-line", nil)
	if err != nil {
		t.Fatalf("NewAreaFeature error: %v", err)
	}

	if !area.Contains(Coordinate{Longitude: 179, Latitude: 0}) {
		t.Fatalf("expected dateline polygon to contain (179, 0)")
	}
	if !area.Contains(Coordinate{Longitude: -179, Latitude: 0}) {
		t.Fatalf("expected dateline polygon to contain (-179, 0)")
	}
	if area.Contains(Coordinate{Longitude: 0, Latitude: 0}) {
		t.Fatalf("expected dateline polygon NOT to contain (0, 0)")
	}
	almostEqual(t, area.Area(), 400, 0.001, "dateline polygon area")
	dist, err := area.DistanceToPoint(Coordinate{Longitude: 0, Latitude: 0})
	if err != nil {
		t.Fatalf("DistanceToPoint error: %v", err)
	}
	if dist <= 18000 {
		t.Fatalf("DistanceToPoint(0, 0) = %v, want > 18000", dist)
	}
}

func TestAreaDistance_UsesNearestEdgeRatherThanOnlyVertices(t *testing.T) {
	area, err := NewAreaFeature([]Coordinate{
		{Longitude: 0, Latitude: 0},
		{Longitude: 20, Latitude: 0},
		{Longitude: 20, Latitude: 1},
		{Longitude: 0, Latitude: 1},
	}, "wide", nil)
	if err != nil {
		t.Fatalf("NewAreaFeature error: %v", err)
	}

	dist, err := area.DistanceToPoint(Coordinate{Longitude: 10, Latitude: -1})
	if err != nil {
		t.Fatalf("DistanceToPoint error: %v", err)
	}
	almostEqual(t, dist, 111.2, 2.0, "distance to nearest edge")
}

func TestInvalidRouteOptions_AreRejectedBeforeRouting(t *testing.T) {
	options := NewOptions()
	options.SpeedKnots = math.NaN()
	options.Algorithm = "guess"

	_, err := Calculate(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 1, Latitude: 1}, options)
	assertErrIs(t, err, ErrOutOfRange, "speed")
}

func TestUnknownRoutingAlgorithm_IsRejectedRatherThanFallingBack(t *testing.T) {
	options := NewOptions()
	options.Algorithm = "guess"

	_, err := Calculate(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 1, Latitude: 1}, options)
	assertErrIs(t, err, ErrInvalidArgument, "algorithm")
}

func TestUnknownPassageRestriction_IsRejectedRatherThanIgnored(t *testing.T) {
	options := NewOptions()
	options.AddRestrictions("not_a_passage")

	_, err := Calculate(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 1, Latitude: 1}, options)
	assertErrIs(t, err, ErrInvalidArgument, "Unknown passage")
}

func TestMovementParser_PreservesWaypointKinds(t *testing.T) {
	legs, err := ParseMovement("Airport GBLHR to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement error: %v", err)
	}
	if len(legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(legs))
	}
	leg := legs[0]
	if leg.FromKind != WaypointAirport {
		t.Fatalf("FromKind = %v, want WaypointAirport", leg.FromKind)
	}
	if leg.ToKind != WaypointPort {
		t.Fatalf("ToKind = %v, want WaypointPort", leg.ToKind)
	}
}

func TestMovement_RejectsSemanticEndpointMismatch(t *testing.T) {
	_, err := CalculateMovementText("Airport CNSHG to Port GBFXT Road", nil, nil, nil, nil, nil)
	assertErrIs(t, err, ErrInvalidArgument, "CNSHG")
	assertErrIs(t, err, ErrInvalidArgument, "declared as Airport")
	assertErrIs(t, err, ErrInvalidArgument, "sea port")
}

func TestMovement_RejectsDisconnectedLegChain(t *testing.T) {
	request := NewMovementRequest(
		&MovementLeg{
			From: LocationFromCoordinate(Coordinate{Longitude: 0, Latitude: 0}, ""),
			To:   LocationFromCoordinate(Coordinate{Longitude: 1, Latitude: 0}, ""),
			Mode: ModeRoad,
			Kind: LegPickup,
		},
		&MovementLeg{
			From: LocationFromCoordinate(Coordinate{Longitude: 2, Latitude: 0}, ""),
			To:   LocationFromCoordinate(Coordinate{Longitude: 3, Latitude: 0}, ""),
			Mode: ModeRoad,
			Kind: LegDelivery,
		},
	)

	_, err := DefaultEngine().CalculateMovement(request)
	assertErrIs(t, err, ErrInvalidArgument, "continuous chain")
}

func TestMovement_RejectsInvalidCargo(t *testing.T) {
	cases := []struct {
		name        string
		cargoTonnes float64
	}{
		{"negative", -1.0},
		{"zero", 0.0},
		{"nan", math.NaN()},
		{"pos_inf", math.Inf(1)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := NewMovementRequest(&MovementLeg{
				From: LocationFromCoordinate(Coordinate{Longitude: 0, Latitude: 0}, ""),
				To:   LocationFromCoordinate(Coordinate{Longitude: 1, Latitude: 0}, ""),
				Mode: ModeRoad,
			})
			request.CargoTonnes = f64Ptr(tc.cargoTonnes)

			_, err := DefaultEngine().CalculateMovement(request)
			assertErrIs(t, err, ErrOutOfRange, "")
		})
	}
}

func TestGeometryFactory_SplitsOrdinaryAntimeridianCrossing(t *testing.T) {
	geometry, err := GeometryFromCoordinates([]Coordinate{
		{Longitude: 170, Latitude: 10},
		{Longitude: -170, Latitude: 20},
	})
	if err != nil {
		t.Fatalf("GeometryFromCoordinates error: %v", err)
	}

	multiLine, ok := geometry.(*MultiLineString)
	if !ok {
		t.Fatalf("expected *MultiLineString, got %T", geometry)
	}
	if len(multiLine.Coordinates) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(multiLine.Coordinates))
	}
	if len(multiLine.Coordinates[0]) != 2 {
		t.Fatalf("expected segment 0 length 2, got %d", len(multiLine.Coordinates[0]))
	}
	if multiLine.Coordinates[0][len(multiLine.Coordinates[0])-1][0] != 180 {
		t.Fatalf("segment 0 last lon = %v, want 180", multiLine.Coordinates[0][len(multiLine.Coordinates[0])-1][0])
	}
	if multiLine.Coordinates[1][0][0] != -180 {
		t.Fatalf("segment 1 first lon = %v, want -180", multiLine.Coordinates[1][0][0])
	}
	for _, seg := range multiLine.Coordinates {
		for _, pos := range seg {
			if pos[0] < -180 || pos[0] > 180 {
				t.Fatalf("position longitude out of bounds [-180, 180]: %v", pos[0])
			}
		}
	}
}

func TestGeometryFactory_SplitsWhenInputContainsExactPositiveBoundary(t *testing.T) {
	geometry, err := GeometryFromCoordinates([]Coordinate{
		{Longitude: 170, Latitude: 0},
		{Longitude: 180, Latitude: 0},
		{Longitude: 190, Latitude: 0},
	})
	if err != nil {
		t.Fatalf("GeometryFromCoordinates error: %v", err)
	}

	multiLine, ok := geometry.(*MultiLineString)
	if !ok {
		t.Fatalf("expected *MultiLineString, got %T", geometry)
	}
	if len(multiLine.Coordinates) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(multiLine.Coordinates))
	}

	wantSeg0 := [][2]float64{{170, 0}, {180, 0}}
	wantSeg1 := [][2]float64{{-180, 0}, {-170, 0}}
	if !reflect.DeepEqual(multiLine.Coordinates[0], wantSeg0) {
		t.Fatalf("segment 0 = %v, want %v", multiLine.Coordinates[0], wantSeg0)
	}
	if !reflect.DeepEqual(multiLine.Coordinates[1], wantSeg1) {
		t.Fatalf("segment 1 = %v, want %v", multiLine.Coordinates[1], wantSeg1)
	}
}

func TestGeometryConverter_RoundTripsMultiLineString(t *testing.T) {
	var geometry Geometry = &MultiLineString{
		Coordinates: [][][2]float64{
			{{170, 0}, {180, 0}},
			{{-180, 0}, {-170, 0}},
		},
	}

	data, err := json.Marshal(geometry)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}
	roundTripped, err := UnmarshalGeometry(data)
	if err != nil {
		t.Fatalf("UnmarshalGeometry error: %v", err)
	}

	if _, ok := roundTripped.(*MultiLineString); !ok {
		t.Fatalf("expected *MultiLineString, got %T", roundTripped)
	}
	if len(roundTripped.Positions()) != 4 {
		t.Fatalf("Positions count = %d, want 4", len(roundTripped.Positions()))
	}
}

func TestLineString_DirectSerialization_RemainsCompatible(t *testing.T) {
	line := LineStringFromCoordinates([]Coordinate{
		{Longitude: 1, Latitude: 2},
		{Longitude: 3, Latitude: 4},
	})

	data, err := json.Marshal(line)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}
	rawJSON := string(data)

	if !strings.Contains(rawJSON, `"type":"LineString"`) {
		t.Fatalf("expected %q in %s", `"type":"LineString"`, rawJSON)
	}
	if !strings.Contains(rawJSON, `"coordinates":[[1,2],[3,4]]`) {
		t.Fatalf("expected %q in %s", `"coordinates":[[1,2],[3,4]]`, rawJSON)
	}
}

func TestGeometryFactory_PreservesTwoPositionsForZeroLengthRoute(t *testing.T) {
	point := Coordinate{Longitude: 1, Latitude: 2}

	geometry, err := GeometryFromCoordinates([]Coordinate{point, point})
	if err != nil {
		t.Fatalf("GeometryFromCoordinates error: %v", err)
	}

	if _, ok := geometry.(*LineString); !ok {
		t.Fatalf("expected *LineString, got %T", geometry)
	}
	if len(geometry.Positions()) != 2 {
		t.Fatalf("Positions count = %d, want 2", len(geometry.Positions()))
	}
}

func TestBlockedRoute_SerializesNullGeometry(t *testing.T) {
	opts := NewOptions()
	opts.AddRestrictions(PassageSuez, PassageGibraltar)

	route, err := Calculate(
		Coordinate{Longitude: 103.85457, Latitude: 1.25760},
		Coordinate{Longitude: 23.62904, Latitude: 37.94056},
		opts,
	)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	if route.Geometry != nil {
		t.Fatalf("expected nil Geometry, got %T", route.Geometry)
	}
	rawJSON, err := route.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	if !strings.Contains(rawJSON, `"geometry":null`) {
		t.Fatalf("expected %q in %s", `"geometry":null`, rawJSON)
	}
	_ = fmt.Sprint // keep fmt if needed; removed below if unused
}
