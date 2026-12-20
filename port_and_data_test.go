package traderouter

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

func newTestPort(code, name, country string, lon, lat, terminal float64, toCountries ...string) *Port {
	if toCountries == nil {
		toCountries = []string{}
	}
	return &Port{
		PortCode:     code,
		Name:         name,
		Country:      country,
		TerminalFlag: terminal,
		ToCountries:  toCountries,
		Coordinate:   Coordinate{Longitude: lon, Latitude: lat},
	}
}

func TestPortFilteringAndMatrix(t *testing.T) {
	db, err := NewPortDatabase([]*Port{
		newTestPort("AAONE", "AAONE", "Aland", 0.0, 0.0, 0.0),
		newTestPort("AATWO", "AATWO", "Aland", 1.0, 0.0, 1.0, "BB"),
		newTestPort("AATHR", "AATHR", "Aland", 2.0, 0.0, 1.0, "cc"),
		newTestPort("BBONE", "BBONE", "Bbland", 10.0, 0.0, 1.0, "AA"),
		newTestPort("CCONE", "CCONE", "Ccland", 10.5, 0.0, 0.0),
	})
	if err != nil {
		t.Fatal(err)
	}
	nearAa := Coordinate{0.1, 0}
	nearCc := Coordinate{10.6, 0}

	if p, _ := db.QueryClosestPort(nearAa, false, "", "", true); p.PortCode != "AAONE" {
		t.Fatalf("got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearAa, true, "", "", true); p.PortCode != "AATWO" {
		t.Fatalf("got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearAa, false, "", "C-C", true); p.PortCode != "AATHR" {
		t.Fatalf("got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearAa, false, "bb land", "", true); p.PortCode != "BBONE" {
		t.Fatalf("got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearAa, false, "ZZ", "", true); p != nil {
		t.Fatalf("expected nil strict filter, got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearAa, false, "ZZ", "", false); p.PortCode != "AAONE" {
		t.Fatalf("expected non-strict fallback AAONE, got %s", p.PortCode)
	}
	if p, _ := db.QueryClosestPort(nearCc, true, "CC", "", false); p.PortCode != "BBONE" {
		t.Fatalf("expected drop only empty filter -> BBONE, got %s", p.PortCode)
	}

	params := NewPortParameters()
	params.CountryPod = "CC"
	params.CountryRestricted = true
	matrix, err := db.GetSelectedPortMatrix(nearAa, nearCc, params)
	if err != nil || len(matrix) != 1 || matrix[0].Origin.PortCode != "AATHR" || matrix[0].Dest.PortCode != "CCONE" {
		t.Fatalf("unexpected restricted matrix: %+v err=%v", matrix, err)
	}

	// Duplicate port code requires disambiguation
	west := newTestPort("XXABC", "West", "XX", -120, 0, 0)
	east := newTestPort("XXABC", "East", "XX", 120, 0, 0)
	dupDB, _ := NewPortDatabase([]*Port{west, east})
	if _, err := dupDB.GetByCode("XXABC"); !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected ambiguous error, got %v", err)
	}
	if p, _ := dupDB.GetByCodeNear("XXABC", Coordinate{121, 0}); p != east {
		t.Fatalf("expected east port")
	}
}

func TestPreferredPortAreasAndDateline(t *testing.T) {
	belgiumCoords := []Coordinate{
		{2.54, 51.13}, {4.18, 50.03}, {5.84, 49.61}, {6.41, 50.38},
		{5.82, 51.12}, {3.83, 51.62}, {2.54, 51.13},
	}
	brussels := Coordinate{4.35, 50.85}
	paris := Coordinate{2.35, 48.86}
	tokyo := Coordinate{139.68, 35.78}

	ports, _ := DefaultEngine().Ports()
	pAntwerp, _ := NewPortProps("BEANR", 250, nil)
	pLeHavre, _ := NewPortProps("FRLEH", 200, nil)
	areaBE, err := NewAreaFeature(belgiumCoords, "BE", []*PortProps{pLeHavre, pAntwerp})
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := ports.GetPreferredPorts(paris, []*AreaFeature{areaBE}, 0, true); len(res) != 0 {
		t.Fatalf("strict area should exclude Paris")
	}
	if res, _ := ports.GetPreferredPorts(paris, []*AreaFeature{areaBE}, 0, false); len(res) != 2 || res[0].PortCode != "BEANR" || res[1].PortCode != "FRLEH" {
		t.Fatalf("non-strict area should pick BEANR then FRLEH for Paris, got %+v", res)
	}
	if res, _ := ports.GetPreferredPorts(tokyo, []*AreaFeature{areaBE}, 0, false); len(res) != 0 {
		t.Fatalf("Tokyo is >2000km from Belgium")
	}
	sorted, _ := ports.GetPreferredPorts(brussels, []*AreaFeature{areaBE}, 0, true)
	if len(sorted) != 2 || sorted[0].PortCode != "BEANR" || sorted[1].PortCode != "FRLEH" {
		t.Fatalf("unexpected sorted preferred ports: %+v", sorted)
	}
	almostEqual(t, *sorted[0].Share, 250.0/450.0, 1e-12, "BEANR share")

	// Custom port with x/y props
	pCustom, _ := NewPortProps("XXCUS", 1.0, map[string]any{"x": "3.2", "y": 51.3})
	areaCustom, _ := NewAreaFeature(belgiumCoords, "BE", []*PortProps{pCustom})
	customRes, err := ports.GetPreferredPorts(brussels, []*AreaFeature{areaCustom}, 0, true)
	if err != nil || len(customRes) != 1 || customRes[0].PortCode != "XXCUS" {
		t.Fatalf("custom preferred port failed: %+v err=%v", customRes, err)
	}

	// Overflow shares rejected
	pHuge1, _ := NewPortProps("FRLEH", math.MaxFloat64, nil)
	pHuge2, _ := NewPortProps("BEANR", math.MaxFloat64, nil)
	areaHuge, _ := NewAreaFeature(belgiumCoords, "BE", []*PortProps{pHuge1, pHuge2})
	if _, err := ports.GetPreferredPorts(brussels, []*AreaFeature{areaHuge}, 0, true); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("expected overflow error, got %v", err)
	}

	// Dateline polygon
	dateline, _ := NewAreaFeature([]Coordinate{{170, -10}, {-170, -10}, {-170, 10}, {170, 10}}, "date-line", nil)
	if !dateline.Contains(Coordinate{179, 0}) || !dateline.Contains(Coordinate{-179, 0}) || dateline.Contains(Coordinate{0, 0}) {
		t.Fatalf("dateline Contains failed")
	}
	almostEqual(t, dateline.Area(), 400.0, 0.001, "dateline area")

	// Multi-route generation
	opts := NewOptions()
	opts.IncludePorts = true
	opts.PortParameters = NewPortParameters()
	opts.PortParameters.PortsInAreasFrom = []*AreaFeature{areaBE}
	routes, err := CalculateRoutes(brussels, tokyo, opts)
	if err != nil || len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d err=%v", len(routes), err)
	}
	codes := []string{routes[0].Properties.PortOrigin.PortCode, routes[1].Properties.PortOrigin.PortCode}
	if !slices.Contains(codes, "FRLEH") || !slices.Contains(codes, "BEANR") {
		t.Fatalf("unexpected origin port codes: %v", codes)
	}
}

func TestEmbeddedAirportsRailHubsAndSupplements(t *testing.T) {
	eng := DefaultEngine()
	unLocodes, err := eng.UnLocodes()
	if err != nil {
		t.Fatal(err)
	}
	if unLocodes.CountWithCoordinates() != 113543 {
		t.Fatalf("CountWithCoordinates = %d, want 113543", unLocodes.CountWithCoordinates())
	}

	airports, err := eng.Airports()
	if err != nil {
		t.Fatal(err)
	}
	if airports.Count() != 8762 {
		t.Fatalf("airports.Count() = %d, want 8762", airports.Count())
	}
	if nearest, _ := airports.FindNearestAirport(Coordinate{-0.4543, 51.4700}); nearest.Code != "GBLHR" {
		t.Fatalf("nearest airport to Heathrow = %s", nearest.Code)
	}

	hubs, err := eng.RailHubs()
	if err != nil {
		t.Fatal(err)
	}
	if hubs.Count() != 241 {
		t.Fatalf("hubs.Count() = %d, want 241", hubs.Count())
	}
	if h, _ := hubs.GetByID("ntad-93"); h == nil || h.Railroads != "BNSF" {
		t.Fatalf("unexpected ntad-93: %+v", h)
	}

	// Supplements add only their function and keep published functions.
	rawFns, err := loadRawUnLocodeFunctions()
	if err != nil {
		t.Fatal(err)
	}
	seaSup, _ := loadFunctionSupplementEntries("unlocode-seaport-supplement.json")
	if len(seaSup) != 14 {
		t.Fatalf("expected 14 sea-port supplements, got %d", len(seaSup))
	}
	for _, e := range seaSup {
		u := unLocodes.GetByCode(e.Code)
		if u == nil || u.Name != e.Name {
			t.Fatalf("sea supplement mismatch for %+v: %+v", e, u)
		}
		orig := rawFns[strings.ToUpper(e.Code)]
		if orig&FuncSeaPort != 0 {
			t.Fatalf("%s already had SeaPort", e.Code)
		}
		if u.Functions != orig|FuncSeaPort {
			t.Fatalf("%s functions = %v, want %v", e.Code, u.Functions, orig|FuncSeaPort)
		}
	}

	// Namesake & airport resolution tests
	if loc, _ := Locate("USPIT"); loc.Source != "unlocode" || loc.Port != nil {
		t.Fatalf("USPIT should resolve via unlocode, got %+v", loc)
	}
	if loc, _ := Locate("CNNGB"); loc.Source != "unlocode" {
		t.Fatalf("CNNGB Locate should return airport, got %+v", loc)
	}
	if res, err := CalculateMovementText("CNNGB to NLRTM Sea", nil, nil, nil, nil, nil); err != nil || res.Legs[0].From.Source != "ports" {
		t.Fatalf("sea-only CNNGB should use port, got %+v err=%v", res, err)
	}
	if _, err := CalculateMovementText("USAAB to NLRTM Sea", nil, nil, nil, nil, nil); err == nil {
		t.Fatalf("expected namesake rejection for USAAB")
	}
	if loc, _ := Locate("FIHEL"); loc.Source != "ports" {
		t.Fatalf("FIHEL spelling variant should resolve via ports, got %+v", loc)
	}
	if loc, _ := Locate("RUNIA"); loc.Source != "ports" {
		t.Fatalf("RUNIA spelling variant should resolve via ports, got %+v", loc)
	}
}

func TestGeoJSONSerialization(t *testing.T) {
	// Zero-length 2-point route preserves 2 positions
	pt := Coordinate{1, 2}
	gZero, err := GeometryFromCoordinates([]Coordinate{pt, pt})
	if err != nil || len(gZero.Positions()) != 2 {
		t.Fatalf("zero-length geometry failed: %+v err=%v", gZero, err)
	}

	// Exact positive boundary split
	gBound, err := GeometryFromCoordinates([]Coordinate{{170, 0}, {180, 0}, {190, 0}})
	if err != nil {
		t.Fatal(err)
	}
	ml, ok := gBound.(*MultiLineString)
	if !ok || len(ml.Coordinates) != 2 {
		t.Fatalf("expected 2-segment MultiLineString, got %T", gBound)
	}
	if ml.Coordinates[0][1][0] != 180 || ml.Coordinates[1][0][0] != -180 {
		t.Fatalf("unexpected boundary split: %+v", ml.Coordinates)
	}

	// Round-trip geometry
	raw, _ := ml.MarshalJSON()
	rt, err := UnmarshalGeometry(raw)
	if err != nil || len(rt.Positions()) != 4 {
		t.Fatalf("UnmarshalGeometry failed: %+v err=%v", rt, err)
	}
}
