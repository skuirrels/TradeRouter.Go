package traderouter

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func mustRoute(t *testing.T) *Feature {
	t.Helper()
	f, err := CalculateByCode("CNSHA", "NLRTM", nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestIsolation_WritingToAReturnedRouteDoesNotChangeLaterRoutes(t *testing.T) {
	want, err := mustRoute(t).ToJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	p := mustRoute(t).Properties
	*p.DistanceBasis, *p.DistanceSource, *p.DurationBasis, *p.GeometryBasis = "a", "b", "c", "d"
	p.PortOrigin.Name = "changed"
	p.PortOrigin.ToCountries[0] = "changed"
	p.PortDest.Coordinate.Latitude = 0
	if got, _ := mustRoute(t).ToJSON(false); got != want {
		t.Fatalf("a later route changed:\n%s\nwant\n%s", got, want)
	}
}

func TestIsolation_SelectedPortMatrixIsACopy(t *testing.T) {
	db, err := NewPortDatabase([]*Port{newTestPort("AAONE", "One", "Aland", 1, 1, 0, "BB")})
	if err != nil {
		t.Fatal(err)
	}
	at := Coordinate{Longitude: 1, Latitude: 1}
	matrix, err := db.GetSelectedPortMatrix(at, at, nil)
	if err != nil || len(matrix) != 1 {
		t.Fatalf("matrix = %v, %v", matrix, err)
	}
	matrix[0].Origin.ToCountries[0] = "changed"
	if p, _ := db.GetByCode("AAONE"); p.ToCountries[0] != "BB" {
		t.Fatal("the port matrix shares destination countries with the database")
	}
}

// Fails under -race if results share memory.
func TestIsolation_ConcurrentCallersMayWriteToTheirOwnRoutes(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := CalculateByCode("CNSHA", "NLRTM", nil)
			if err != nil {
				t.Error(err)
				return
			}
			*f.Properties.DistanceBasis = "mine"
			f.Properties.PortOrigin.Name = "mine"
			if _, err := f.ToJSON(false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestIsolation_MovementLegsDoNotShareAPort(t *testing.T) {
	plan := PlanFrom(PortWaypoint("GBFXT")).
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea)
	res, err := CalculateMovement(NewMovementRequest(plan.Legs()...))
	if err != nil {
		t.Fatal(err)
	}
	ports := []*Port{
		res.Legs[0].To.Port, res.Legs[0].Feature.Properties.PortDest,
		res.Legs[1].From.Port, res.Legs[1].Feature.Properties.PortOrigin,
	}
	for i, p := range ports {
		if p == nil || p.Name != "Singapore" {
			t.Fatalf("port %d = %+v, want an unmodified Singapore", i, p)
		}
		p.Name = "changed"
	}
}

func TestIsolation_DatabaseLookupsReturnCopies(t *testing.T) {
	e := DefaultEngine()
	ports, err := e.Ports()
	if err != nil {
		t.Fatal(err)
	}
	unLocodes, err := e.UnLocodes()
	if err != nil {
		t.Fatal(err)
	}
	airports, err := e.Airports()
	if err != nil {
		t.Fatal(err)
	}
	hubs, err := e.RailHubs()
	if err != nil {
		t.Fatal(err)
	}
	at := Coordinate{Longitude: 1.3, Latitude: 51.9}
	portLookups := map[string]func() *Port{
		"All":              func() *Port { return ports.All()[0] },
		"Candidates":       func() *Port { c, _ := ports.GetByCodeCandidates("GBFXT"); return c[0] },
		"GetByCode":        func() *Port { p, _ := ports.GetByCode("GBFXT"); return p },
		"GetByCodeNear":    func() *Port { p, _ := ports.GetByCodeNear("GBFXT", at); return p },
		"FindNearest":      func() *Port { p, _ := ports.FindNearestPort(at); return p },
		"Closest":          func() *Port { p, _ := ports.QueryClosestPort(at, true, "", "", true); return p },
		"ClosestNonStrict": func() *Port { p, _ := ports.QueryClosestPort(at, true, "", "", false); return p },
		"Locate":           func() *Port { l, _ := e.Locate("GBFXT"); return l.Port },
	}
	for name, get := range portLookups {
		want := get().clone()
		p := get()
		p.Name = "changed"
		if len(p.ToCountries) > 0 {
			p.ToCountries[0] = "changed"
		}
		if got := get(); !reflect.DeepEqual(got, want) {
			t.Errorf("ports %s: got %+v, want %+v", name, got, want)
		}
	}
	unLocodeLookups := map[string]func() *UnLocode{
		"UnLocodes.GetByCode":  func() *UnLocode { return unLocodes.GetByCode("GBLHR") },
		"Airports.All":         func() *UnLocode { return airports.All()[0] },
		"Airports.GetByCode":   func() *UnLocode { u, _ := airports.GetByCode("GBLHR"); return u },
		"Airports.FindNearest": func() *UnLocode { u, _ := airports.FindNearestAirport(at); return u },
	}
	for name, get := range unLocodeLookups {
		want := get().clone()
		u := get()
		u.Name = "changed"
		u.Coordinate.Latitude = 0
		if got := get(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	first := hubs.All()[0]
	coded := ""
	for _, h := range hubs.All() {
		if h.Code != "" {
			coded = h.Code
			break
		}
	}
	hubLookups := map[string]func() *RailHub{
		"All":         func() *RailHub { return hubs.All()[0] },
		"GetByID":     func() *RailHub { h, _ := hubs.GetByID(first.ID); return h },
		"GetByCode":   func() *RailHub { h, _ := hubs.GetByCode(coded); return h[0] },
		"FindNearest": func() *RailHub { h, _ := hubs.FindNearestRailHub(first.Coordinate); return h },
	}
	for name, get := range hubLookups {
		want := get().clone()
		get().Name = "changed"
		if got := get(); !reflect.DeepEqual(got, want) {
			t.Errorf("rail hubs %s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestIsolation_DatabaseConstructorsCopyTheirInput(t *testing.T) {
	port := newTestPort("AAONE", "One", "Aland", 1, 1, 0, "BB")
	ports, err := NewPortDatabase([]*Port{port})
	if err != nil {
		t.Fatal(err)
	}
	entry := &UnLocode{Code: "AAONE", Name: "One", Coordinate: &Coordinate{Longitude: 1, Latitude: 1}}
	unLocodes := NewUnLocodeDatabase([]*UnLocode{nil, entry})
	port.Name, port.ToCountries[0] = "changed", "changed"
	entry.Name, entry.Coordinate.Latitude = "changed", 9
	if p, _ := ports.GetByCode("AAONE"); p.Name != "One" || p.ToCountries[0] != "BB" {
		t.Errorf("port = %+v", p)
	}
	if u := unLocodes.GetByCode("AAONE"); u.Name != "One" || u.Coordinate.Latitude != 1 {
		t.Errorf("entry = %+v", u)
	}
}

func TestIsolation_GraphEdgesAreCopies(t *testing.T) {
	g, err := DefaultEngine().Graph()
	if err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func(int) ([]GraphEdge, error){"out": g.GetEdges, "in": g.GetIncomingEdges} {
		snapshot := func() [][]GraphEdge {
			var all [][]GraphEdge
			for id := range 50 {
				edges, err := get(id)
				if err != nil {
					t.Fatal(err)
				}
				all = append(all, slices.Clone(edges))
			}
			return all
		}
		want := snapshot()
		for id := range 50 {
			edges, _ := get(id)
			for i := range edges {
				edges[i].TargetNodeID = 0
			}
			_ = append(edges, GraphEdge{TargetNodeID: 0})
		}
		if !reflect.DeepEqual(snapshot(), want) {
			t.Errorf("%s: writing to returned edges changed the graph", name)
		}
	}
}

func TestIsolation_PlanLegsAreCopies(t *testing.T) {
	coord := Coordinate{Longitude: 1, Latitude: 51}
	origin := WaypointFrom(Location{Coordinate: &coord, Name: "Yard"}, WaypointPlace)
	plan := PlanFromPickups(CollectFrom(origin, Kg(100), Teu(1)).To(PortWaypoint("GBFXT"), ModeRoad))
	want := plan.Legs()
	coord.Latitude = 9
	leg := plan.Legs()[0]
	leg.Mode = ModeAir
	*leg.Run, *leg.StopKg, *leg.StopTeu, leg.From.Coordinate.Latitude = "x", 9, 9, 9
	if got := plan.Legs(); !reflect.DeepEqual(got, want) || got[0].From.Coordinate.Latitude != 51 {
		t.Fatalf("plan changed: %+v", got[0])
	}
}

func TestIsolation_RequestsDoNotShareTheDefaultEstimator(t *testing.T) {
	old := *DefaultDistanceDecayEstimator
	defer func() { *DefaultDistanceDecayEstimator = old }()
	coefficient := func(r *MovementRequest) *float64 {
		return &r.RoadDistanceEstimator.(*DistanceDecayRoadDistanceEstimator).Coefficient
	}
	first, second := NewMovementRequest(), NewMovementRequest()
	*coefficient(first) = 9
	DefaultDistanceDecayEstimator.Coefficient = 8
	if got := *coefficient(second); got != DefaultDistanceDecayCoefficient {
		t.Fatalf("an existing request's coefficient changed to %v", got)
	}
}

func TestMovement_AReplacedDefaultEstimatorAppliesToNewMovements(t *testing.T) {
	old := DefaultDistanceDecayEstimator
	defer func() { DefaultDistanceDecayEstimator = old }()
	run := func() (*MovementResult, error) {
		return CalculateMovementText("GBLGW to GBFXT Road", nil, nil, nil, nil, nil)
	}

	DefaultDistanceDecayEstimator = &DistanceDecayRoadDistanceEstimator{Coefficient: 3, Exponent: 1}
	res, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if got := *res.Legs[0].Feature.Properties.DistanceSource; got != "distance-decay-3x^1" {
		t.Errorf("distance source = %s", got)
	}

	DefaultDistanceDecayEstimator = nil
	_, err = run()
	assertErrIs(t, err, ErrInvalidArgument, "estimator cannot be null")
}

func TestEstimators_LiteralsWorkAndTheModelNamesTheCurrentValues(t *testing.T) {
	req := &RoadDistanceEstimateRequest{StraightLineDistanceKm: 100}
	for want, est := range map[string]RoadDistanceEstimator{
		"distance-decay-1.5x^0.95": &DistanceDecayRoadDistanceEstimator{Coefficient: 1.5, Exponent: 0.95},
		"circuity-1.4":             &CircuityRoadDistanceEstimator{Factor: 1.4},
	} {
		if got, err := est.Estimate(req); err != nil || got.Model != want {
			t.Errorf("got %+v, %v; want model %s", got, err, want)
		}
	}
	for _, est := range []RoadDistanceEstimator{
		&DistanceDecayRoadDistanceEstimator{},
		&DistanceDecayRoadDistanceEstimator{Coefficient: 1.5, Exponent: math.NaN()},
		&CircuityRoadDistanceEstimator{},
	} {
		if got, err := est.Estimate(req); err == nil {
			t.Errorf("%+v: got %+v, want an error", est, got)
		}
	}
}

func TestLazyEngine_AFactoryPanicIsRepeatedNotSwallowed(t *testing.T) {
	calls := 0
	e, err := NewLazyEngine(
		func() (*MaritimeGraph, error) { calls++; panic("graph boom") },
		func() (*PortDatabase, error) { panic("ports boom") },
	)
	if err != nil {
		t.Fatal(err)
	}
	recovered := func(f func()) (v any) {
		defer func() { v = recover() }()
		f()
		return nil
	}
	for range 2 {
		if v := recovered(func() { _, _ = e.Graph() }); v != "graph boom" {
			t.Fatalf("Graph panic = %v", v)
		}
		if v := recovered(func() { _, _ = e.Ports() }); v != "ports boom" {
			t.Fatalf("Ports panic = %v", v)
		}
	}
	if v := recovered(func() { _, _ = e.CalculateRoute(Coordinate{}, Coordinate{Longitude: 1}, nil) }); v != "graph boom" {
		t.Fatalf("CalculateRoute panic = %v", v)
	}
	if calls != 1 {
		t.Fatalf("factory ran %d times, want 1", calls)
	}
}

func TestMovement_PaddedLiteralCodesMatchOverrides(t *testing.T) {
	override := Coordinate{Longitude: 121.8, Latitude: 31.3}
	for _, code := range []string{"CNSHA", " CNSHA ", "cnsha", "\tcnSha\n"} {
		leg := &MovementLeg{From: Location{Code: code}, To: Location{Code: "NLRTM"}, Mode: ModeSea}
		req := NewMovementRequest(leg)
		req.Coordinates["CNSHA"] = override
		req.AdditionalLocationFunctions["CNSHA"] = FuncSeaPort
		res, err := CalculateMovement(req)
		if err != nil {
			t.Fatalf("%q: %v", code, err)
		}
		if leg.From.Code != code || req.Legs[0] != leg {
			t.Fatalf("%q: the caller's request was modified", code)
		}
		if from := res.Legs[0].From; from.Coordinate != override || from.Code != strings.TrimSpace(code) {
			t.Errorf("%q resolved to %+v", code, from)
		}
	}
}

type caseSensitiveResolver map[string]Coordinate

func (r caseSensitiveResolver) TryResolve(code string) (Coordinate, string, bool) {
	c, ok := r[code]
	return c, "", ok
}

func TestMovement_LiteralCodesKeepTheirCaseForACustomResolver(t *testing.T) {
	depot := Coordinate{Longitude: 5, Latitude: 52}
	for _, code := range []string{"MyDepot", " MyDepot "} {
		req := NewMovementRequest(&MovementLeg{From: Location{Code: code}, To: Location{Code: "NLRTM"}, Mode: ModeRoad})
		req.Resolver = caseSensitiveResolver{"MyDepot": depot}
		res, err := CalculateMovement(req)
		if err != nil {
			t.Fatalf("%q: %v", code, err)
		}
		if from := res.Legs[0].From; from.Coordinate != depot || from.Code != "MyDepot" {
			t.Errorf("%q resolved to %+v", code, from)
		}
	}
}

func TestMovement_WhitespaceOnlyCodeIsRejectedEvenWithACoordinate(t *testing.T) {
	c := Coordinate{Longitude: 5, Latitude: 52}
	for _, from := range []Location{{Code: "  "}, {Code: "  ", Coordinate: &c}} {
		_, err := CalculateMovement(NewMovementRequest(&MovementLeg{From: from, To: Location{Code: "NLRTM"}, Mode: ModeRoad}))
		assertErrIs(t, err, ErrInvalidArgument, "cannot be blank")
	}
}

// Expected values were produced by .NET 10 and 11 with InvariantCulture.
func TestFormatNumberCommas_RoundsLikeDotNet(t *testing.T) {
	for _, tc := range []struct {
		value    float64
		decimals int
		want     string
	}{
		{0.5, 0, "0"}, {1.5, 0, "2"}, {2.5, 0, "2"}, {3.5, 0, "4"},
		{12.5, 0, "12"}, {13.5, 0, "14"}, {1234.5, 0, "1,234"}, {1235.5, 0, "1,236"},
		{0.25, 1, "0.2"}, {0.35, 1, "0.3"}, {0.75, 1, "0.8"}, {-0.4, 0, "-0"},
	} {
		if got := formatNumberCommas(tc.value, tc.decimals); got != tc.want {
			t.Errorf("formatNumberCommas(%v, %d) = %s, want %s", tc.value, tc.decimals, got, tc.want)
		}
	}
}
