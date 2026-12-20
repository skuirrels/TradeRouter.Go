package traderouter

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestRoutingPortCodeAlias(t *testing.T) {
	opts := NewOptions()
	opts.AddRestrictions(PassageSuez)
	opts.ReturnPassages = true
	route, err := CalculateByCode("AEJEA", "AGSJO", opts)
	if err != nil {
		t.Fatal(err)
	}
	if route.Properties.PortOrigin.PortCode != "AEJEA" || route.Properties.PortDest.PortCode != "AGSJS" {
		t.Fatalf("unexpected ports: %s -> %s", route.Properties.PortOrigin.PortCode, route.Properties.PortDest.PortCode)
	}
	passages := *route.Properties.TraversedPassages
	if !slices.Contains(passages, PassageOrmuz) || !slices.Contains(passages, PassageSouthAfrica) || slices.Contains(passages, PassageSuez) {
		t.Fatalf("unexpected passages: %v", passages)
	}

	aliasCases := [][2]string{
		{"AGSJO", "AGSJS"},
		{"JOAQJ", "JOAQB"},
		{"CNNBO", "CNNGB"},
		{"CNTNG", "CNTSN"},
	}
	ports, _ := DefaultEngine().Ports()
	for _, tc := range aliasCases {
		if p, _ := ports.GetByCode(tc[0]); p != nil {
			t.Fatalf("%s should not be directly in port list", tc[0])
		}
		viaAlias, err := CalculateByCode("AEJEA", tc[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		direct, err := CalculateByCode("AEJEA", tc[1], nil)
		if err != nil {
			t.Fatal(err)
		}
		if viaAlias.Properties.PortDest.PortCode != tc[1] || viaAlias.Properties.Length != direct.Properties.Length {
			t.Fatalf("alias mismatch for %s -> %s", tc[0], tc[1])
		}
	}

	if _, err := CalculateByCode("AEJEA", "XXZZZ", nil); !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), "XXZZZ") {
		t.Fatalf("expected unknown port error, got %v", err)
	}
}

func TestPortCodeAliasesIntegrity(t *testing.T) {
	aliases, err := LoadPortCodeAliases()
	if err != nil {
		t.Fatal(err)
	}
	if len(aliases) <= 50 {
		t.Fatalf("expected > 50 aliases, got %d", len(aliases))
	}
	ports, _ := DefaultEngine().Ports()
	unLocodes, _ := DefaultEngine().UnLocodes()
	for code, portCode := range aliases {
		cands, _ := ports.GetByCodeCandidates(code)
		if len(cands) != 0 {
			t.Fatalf("%s must not shadow port-list record", code)
		}
		u := unLocodes.GetByCode(code)
		if u == nil || !u.IsSeaPort() {
			t.Fatalf("%s must be a UN/LOCODE sea port", code)
		}
		listed := unLocodes.GetByCode(portCode)
		if listed != nil {
			if !listed.IsAirport() || listed.IsSeaPort() || !hasAirportWord(listed.Name) {
				t.Fatalf("%s must be absent or a named airport: %+v", portCode, listed)
			}
		}
		targetCands, _ := ports.GetByCodeCandidates(portCode)
		if len(targetCands) != 1 {
			t.Fatalf("%s must map to one %s record, got %d", code, portCode, len(targetCands))
		}
	}
}

func TestMarseilleToCapeTown(t *testing.T) {
	origin := Coordinate{5.333333, 43.333333}
	dest := Coordinate{18.366667, -33.916667}

	route, err := Calculate(origin, dest, NewOptions())
	if err != nil {
		t.Fatal(err)
	}
	if route.Properties.Units != "km" {
		t.Fatalf("got units %q", route.Properties.Units)
	}
	almostEqual(t, route.Properties.Length, 10986.505, 1.0, "Marseille-CapeTown no append")
	if len(route.Geometry.Positions()) != 59 {
		t.Fatalf("expected 59 points, got %d", len(route.Geometry.Positions()))
	}

	optsAStar := NewOptions()
	optsAStar.Algorithm = "astar"
	routeAStar, err := Calculate(origin, dest, optsAStar)
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, routeAStar.Properties.Length, route.Properties.Length, 1e-3, "A* vs Dijkstra")

	optsAppend := NewOptions()
	optsAppend.AppendOriginDestination = true
	appended, err := Calculate(origin, dest, optsAppend)
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, appended.Properties.Length, 10996.763, 1.0, "Marseille-CapeTown append")
	pos := appended.Geometry.Positions()
	if len(pos) != 61 {
		t.Fatalf("expected 61 points, got %d", len(pos))
	}
	almostEqual(t, pos[0][0], origin.Longitude, 1e-5, "origin lon")
	almostEqual(t, pos[len(pos)-1][1], dest.Latitude, 1e-5, "dest lat")

	optsMi := NewOptions()
	optsMi.Units = UnitMiles
	rMi, _ := Calculate(origin, dest, optsMi)
	almostEqual(t, rMi.Properties.Length, 6826.70, 1.0, "miles")
	almostEqual(t, rMi.Properties.DurationHours, 370.77, 0.5, "miles duration")

	optsNm := NewOptions()
	optsNm.Units = UnitNauticalMiles
	rNm, _ := Calculate(origin, dest, optsNm)
	almostEqual(t, rNm.Properties.Length, 5932.24, 1.0, "naut")
	almostEqual(t, rNm.Properties.DurationHours, 370.77, 0.5, "naut duration")
}

func TestShanghaiToRotterdamAndTransPacific(t *testing.T) {
	opts := NewOptions()
	opts.AppendOriginDestination = true
	route, err := Calculate(Coordinate{121.47, 31.23}, Coordinate{4.48, 51.92}, opts)
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, route.Properties.Length, 19646.929, 2.0, "Shanghai-Rotterdam")
	if len(route.Geometry.Positions()) != 159 {
		t.Fatalf("expected 159 points, got %d", len(route.Geometry.Positions()))
	}

	pac, err := Calculate(Coordinate{139.64, 35.44}, Coordinate{-118.24, 33.74}, opts)
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, pac.Properties.Length, 9126.579, 2.0, "Yokohama-LA")
	ml, ok := pac.Geometry.(*MultiLineString)
	if !ok || len(ml.Coordinates) != 2 {
		t.Fatalf("expected 2-segment MultiLineString, got %T", pac.Geometry)
	}
	for _, seg := range ml.Coordinates {
		if len(seg) < 2 {
			t.Fatalf("segment too short: %d", len(seg))
		}
		for i, p := range seg {
			if p[0] < -180 || p[0] > 180 {
				t.Fatalf("lon out of RFC7946 bounds: %v", p[0])
			}
			if i > 0 && math.Abs(p[0]-seg[i-1][0]) > 180 {
				t.Fatalf("segment crosses antimeridian: %v -> %v", seg[i-1][0], p[0])
			}
		}
	}
	rawJSON, err := pac.ToJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatal(err)
	}
	geom := doc["geometry"].(map[string]any)
	if geom["type"] != "MultiLineString" {
		t.Fatalf("expected MultiLineString JSON, got %v", geom["type"])
	}
}

func TestCorrectnessRegressions(t *testing.T) {
	// Directed graph backward search
	g := NewMaritimeGraph()
	a, _ := g.AddNode(Coordinate{0, 0})
	b, _ := g.AddNode(Coordinate{1, 0})
	c, _ := g.AddNode(Coordinate{2, 0})
	_ = g.AddDirectedEdge(a, b, 1, "")
	_ = g.AddDirectedEdge(b, c, 1, "")
	if err := g.BuildIndex(); err != nil {
		t.Fatal(err)
	}
	lenKm, path, err := g.ShortestPath(Coordinate{0, 0}, Coordinate{2, 0}, nil, "dijkstra")
	if err != nil || lenKm != 2 || len(path) != 3 {
		t.Fatalf("directed shortest path failed: len=%v path=%v err=%v", lenKm, path, err)
	}
	if _, err := g.AddNode(Coordinate{3, 0}); !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected read-only error, got %v", err)
	}

	// A* admissible with custom weights below geodesic distance
	g2 := NewMaritimeGraph()
	a, _ = g2.AddNode(Coordinate{0, 0})
	b, _ = g2.AddNode(Coordinate{0, 10})
	c, _ = g2.AddNode(Coordinate{2, 0})
	_ = g2.AddDirectedEdge(a, c, 10, "")
	_ = g2.AddDirectedEdge(a, b, 1, "")
	_ = g2.AddDirectedEdge(b, c, 1, "")
	_ = g2.BuildIndex()
	dLen, _, _ := g2.ShortestPath(Coordinate{0, 0}, Coordinate{2, 0}, nil, "dijkstra")
	aLen, _, _ := g2.ShortestPath(Coordinate{0, 0}, Coordinate{2, 0}, nil, "astar")
	if dLen != 2 || aLen != 2 {
		t.Fatalf("custom weights optimality failed: d=%v a=%v", dLen, aLen)
	}

	// Invalid options rejected
	badOpts := NewOptions()
	badOpts.SpeedKnots = math.NaN()
	if _, err := Calculate(Coordinate{0, 0}, Coordinate{1, 1}, badOpts); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange for NaN speed, got %v", err)
	}
	badAlg := NewOptions()
	badAlg.Algorithm = "guess"
	if _, err := Calculate(Coordinate{0, 0}, Coordinate{1, 1}, badAlg); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected error for unknown algorithm, got %v", err)
	}
	badRes := NewOptions()
	badRes.AddRestrictions("not_a_passage")
	if _, err := Calculate(Coordinate{0, 0}, Coordinate{1, 1}, badRes); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected error for unknown passage, got %v", err)
	}
}

func TestSingleRouteCustomGraphProvenance(t *testing.T) {
	g := NewMaritimeGraph()
	_ = g.AddEdge(Coordinate{0, 0}, Coordinate{1, 0}, nil, "")
	_ = g.BuildIndex()
	ports, _ := NewPortDatabase(nil)
	eng, err := NewEngine(g, ports)
	if err != nil {
		t.Fatal(err)
	}
	r, err := eng.CalculateRoute(Coordinate{0, 0}, Coordinate{1, 0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if *r.Properties.DistanceSource != "custom_graph" || *r.Properties.DistanceBasis != "maritime_network" {
		t.Fatalf("unexpected provenance: %v / %v", *r.Properties.DistanceBasis, *r.Properties.DistanceSource)
	}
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
