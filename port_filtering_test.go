package traderouter

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// Synthetic ports on the equator, so every expected choice follows from the fixture alone.
var (
	b3NearAaOne = Coordinate{Longitude: 0.1, Latitude: 0}
	b3NearCcOne = Coordinate{Longitude: 10.6, Latitude: 0}
)

func b3CreatePortDatabase(t *testing.T) *PortDatabase {
	t.Helper()
	db, err := NewPortDatabase([]*Port{
		newTestPort("AAONE", "AAONE", "Aland", 0.0, 0.0, 0.0),
		newTestPort("AATWO", "AATWO", "Aland", 1.0, 0.0, 1.0, "BB"),
		newTestPort("AATHR", "AATHR", "Aland", 2.0, 0.0, 1.0, "cc"),
		newTestPort("BBONE", "BBONE", "Bbland", 10.0, 0.0, 1.0, "AA"),
		newTestPort("CCONE", "CCONE", "Ccland", 10.5, 0.0, 0.0),
	})
	if err != nil {
		t.Fatalf("NewPortDatabase failed: %v", err)
	}
	return db
}

func b3CreateEquatorEngine(t *testing.T) *RouterEngine {
	t.Helper()
	graph := NewMaritimeGraph()
	for lon := 0; lon < 11; lon++ {
		if err := graph.AddEdge(
			Coordinate{Longitude: float64(lon), Latitude: 0},
			Coordinate{Longitude: float64(lon + 1), Latitude: 0},
			nil,
			"",
		); err != nil {
			t.Fatalf("AddEdge(%d) failed: %v", lon, err)
		}
	}
	if err := graph.BuildIndex(); err != nil {
		t.Fatalf("BuildIndex failed: %v", err)
	}
	engine, err := NewEngine(graph, b3CreatePortDatabase(t))
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	return engine
}

func TestPortFiltering_QueryClosestPort_WithoutFilters_ReturnsNearestPort(t *testing.T) {
	got, err := b3CreatePortDatabase(t).QueryClosestPort(b3NearAaOne, false, "", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort failed: %v", err)
	}
	if got == nil || got.PortCode != "AAONE" {
		t.Fatalf("expected AAONE, got %v", got)
	}
}

func TestPortFiltering_QueryClosestPort_OnlyTerminals_SkipsNearerNonTerminal(t *testing.T) {
	got, err := b3CreatePortDatabase(t).QueryClosestPort(b3NearAaOne, true, "", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort failed: %v", err)
	}
	if got == nil || got.PortCode != "AATWO" {
		t.Fatalf("expected AATWO, got %v", got)
	}
}

func TestPortFiltering_QueryClosestPort_ToCountry_KeepsOnlyPortsServingThatCountry(t *testing.T) {
	cases := []struct {
		toCountry string
		expected  string
	}{
		{"BB", "AATWO"},
		{"cc", "AATHR"},
		{"C-C", "AATHR"},
	}

	for _, tc := range cases {
		t.Run(tc.toCountry, func(t *testing.T) {
			got, err := b3CreatePortDatabase(t).QueryClosestPort(b3NearAaOne, false, "", tc.toCountry, true)
			if err != nil {
				t.Fatalf("QueryClosestPort failed: %v", err)
			}
			if got == nil || got.PortCode != tc.expected {
				t.Fatalf("expected %s, got %v", tc.expected, got)
			}
		})
	}
}

func TestPortFiltering_QueryClosestPort_Country_MatchesCodePrefixOrCountryName(t *testing.T) {
	cases := []string{"BB", "Bbland", "bb land"}

	for _, country := range cases {
		t.Run(country, func(t *testing.T) {
			got, err := b3CreatePortDatabase(t).QueryClosestPort(b3NearAaOne, false, country, "", true)
			if err != nil {
				t.Fatalf("QueryClosestPort failed: %v", err)
			}
			if got == nil || got.PortCode != "BBONE" {
				t.Fatalf("expected BBONE, got %v", got)
			}
		})
	}
}

func TestPortFiltering_QueryClosestPort_StrictFilterMatchingNothing_ReturnsNull(t *testing.T) {
	db := b3CreatePortDatabase(t)

	gotCountry, err := db.QueryClosestPort(b3NearAaOne, false, "ZZ", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(country=ZZ) failed: %v", err)
	}
	if gotCountry != nil {
		t.Fatalf("expected nil for country=ZZ, got %v", gotCountry)
	}

	gotToCountry, err := db.QueryClosestPort(b3NearAaOne, false, "", "ZZ", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(toCountry=ZZ) failed: %v", err)
	}
	if gotToCountry != nil {
		t.Fatalf("expected nil for toCountry=ZZ, got %v", gotToCountry)
	}
}

func TestPortFiltering_QueryClosestPort_NonStrictFilterMatchingNothing_FallsBackToNearestPort(t *testing.T) {
	db := b3CreatePortDatabase(t)

	gotCountry, err := db.QueryClosestPort(b3NearAaOne, false, "ZZ", "", false)
	if err != nil {
		t.Fatalf("QueryClosestPort(country=ZZ, strict=false) failed: %v", err)
	}
	if gotCountry == nil || gotCountry.PortCode != "AAONE" {
		t.Fatalf("expected AAONE, got %v", gotCountry)
	}

	gotToCountry, err := db.QueryClosestPort(b3NearAaOne, false, "", "ZZ", false)
	if err != nil {
		t.Fatalf("QueryClosestPort(toCountry=ZZ, strict=false) failed: %v", err)
	}
	if gotToCountry == nil || gotToCountry.PortCode != "AAONE" {
		t.Fatalf("expected AAONE, got %v", gotToCountry)
	}
}

func TestPortFiltering_QueryClosestPort_NonStrict_DropsOnlyTheFilterThatMatchesNothing(t *testing.T) {
	// CCONE is the only Ccland port and is not a terminal, so the country filter is dropped
	// while the terminal filter still applies.
	db := b3CreatePortDatabase(t)

	strictPort, err := db.QueryClosestPort(b3NearCcOne, true, "CC", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(strict=true) failed: %v", err)
	}
	if strictPort != nil {
		t.Fatalf("expected nil when strict=true, got %v", strictPort)
	}

	nonStrictPort, err := db.QueryClosestPort(b3NearCcOne, true, "CC", "", false)
	if err != nil {
		t.Fatalf("QueryClosestPort(strict=false) failed: %v", err)
	}
	if nonStrictPort == nil || nonStrictPort.PortCode != "BBONE" {
		t.Fatalf("expected BBONE when strict=false, got %v", nonStrictPort)
	}
}

func TestPortFiltering_QueryClosestPort_OnlyTerminalsWithNoTerminals_RespectsStrict(t *testing.T) {
	db, err := NewPortDatabase([]*Port{newTestPort("AAONE", "AAONE", "Aland", 0.0, 0.0, 0.0)})
	if err != nil {
		t.Fatalf("NewPortDatabase failed: %v", err)
	}

	strictPort, err := db.QueryClosestPort(b3NearAaOne, true, "", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(strict=true) failed: %v", err)
	}
	if strictPort != nil {
		t.Fatalf("expected nil when strict=true, got %v", strictPort)
	}

	nonStrictPort, err := db.QueryClosestPort(b3NearAaOne, true, "", "", false)
	if err != nil {
		t.Fatalf("QueryClosestPort(strict=false) failed: %v", err)
	}
	if nonStrictPort == nil || nonStrictPort.PortCode != "AAONE" {
		t.Fatalf("expected AAONE when strict=false, got %v", nonStrictPort)
	}
}

func TestPortFiltering_GetSelectedPortMatrix_AppliesLoadingAndDischargeCountries(t *testing.T) {
	parameters := NewPortParameters()
	parameters.CountryPol = "AA"
	parameters.CountryPod = "BB"

	matrix, err := b3CreatePortDatabase(t).GetSelectedPortMatrix(b3NearAaOne, b3NearCcOne, parameters)
	if err != nil {
		t.Fatalf("GetSelectedPortMatrix failed: %v", err)
	}
	if len(matrix) != 1 {
		t.Fatalf("expected 1 pair, got %d", len(matrix))
	}
	if matrix[0].Origin.PortCode != "AAONE" {
		t.Fatalf("expected Origin AAONE, got %q", matrix[0].Origin.PortCode)
	}
	if matrix[0].Dest.PortCode != "BBONE" {
		t.Fatalf("expected Dest BBONE, got %q", matrix[0].Dest.PortCode)
	}
	if matrix[0].Origin.Share == nil || *matrix[0].Origin.Share != 1.0 {
		t.Fatalf("expected Origin.Share 1.0, got %v", matrix[0].Origin.Share)
	}
	if matrix[0].Dest.Share == nil || *matrix[0].Dest.Share != 1.0 {
		t.Fatalf("expected Dest.Share 1.0, got %v", matrix[0].Dest.Share)
	}
}

func TestPortFiltering_GetSelectedPortMatrix_CountryRestricted_RequiresOriginPortToServeDischargeCountry(t *testing.T) {
	unrestricted := NewPortParameters()
	unrestricted.CountryPod = "CC"

	restricted := NewPortParameters()
	restricted.CountryPod = "CC"
	restricted.CountryRestricted = true

	db := b3CreatePortDatabase(t)

	unrestrictedMatrix, err := db.GetSelectedPortMatrix(b3NearAaOne, b3NearCcOne, unrestricted)
	if err != nil {
		t.Fatalf("GetSelectedPortMatrix(unrestricted) failed: %v", err)
	}
	if len(unrestrictedMatrix) == 0 || unrestrictedMatrix[0].Origin.PortCode != "AAONE" {
		t.Fatalf("expected unrestricted Origin AAONE, got %+v", unrestrictedMatrix)
	}

	matrix, err := db.GetSelectedPortMatrix(b3NearAaOne, b3NearCcOne, restricted)
	if err != nil {
		t.Fatalf("GetSelectedPortMatrix(restricted) failed: %v", err)
	}
	if len(matrix) == 0 {
		t.Fatal("expected non-empty restricted matrix")
	}
	if matrix[0].Origin.PortCode != "AATHR" {
		t.Fatalf("expected restricted Origin AATHR, got %q", matrix[0].Origin.PortCode)
	}
	if matrix[0].Dest.PortCode != "CCONE" {
		t.Fatalf("expected restricted Dest CCONE, got %q", matrix[0].Dest.PortCode)
	}
}

func TestPortFiltering_GetSelectedPortMatrix_StrictFilterWithNoMatch_ReturnsEmptyMatrix(t *testing.T) {
	parameters := NewPortParameters()
	parameters.CountryPol = "ZZ"

	matrix, err := b3CreatePortDatabase(t).GetSelectedPortMatrix(b3NearAaOne, b3NearCcOne, parameters)
	if err != nil {
		t.Fatalf("GetSelectedPortMatrix failed: %v", err)
	}
	if len(matrix) != 0 {
		t.Fatalf("expected empty matrix, got %d entries", len(matrix))
	}
}

func TestPortFiltering_CalculateRoute_IncludePortsWithCountryRestriction_RoutesFromFilteredPort(t *testing.T) {
	engine := b3CreateEquatorEngine(t)
	options := NewOptions()
	options.IncludePorts = true
	options.PortParameters = NewPortParameters()
	options.PortParameters.CountryPod = "CC"
	options.PortParameters.CountryRestricted = true

	route, err := engine.CalculateRoute(b3NearAaOne, b3NearCcOne, options)
	if err != nil {
		t.Fatalf("CalculateRoute failed: %v", err)
	}
	if route.Properties.PortOrigin == nil || route.Properties.PortOrigin.PortCode != "AATHR" {
		t.Fatalf("expected PortOrigin AATHR, got %v", route.Properties.PortOrigin)
	}
	if route.Properties.PortDest == nil || route.Properties.PortDest.PortCode != "CCONE" {
		t.Fatalf("expected PortDest CCONE, got %v", route.Properties.PortDest)
	}
	if route.Geometry == nil || len(route.Geometry.Positions()) == 0 {
		t.Fatal("expected non-empty route geometry")
	}
	almostEqual(t, route.Geometry.Positions()[0][0], 2.0, 1e-9, "first route coordinate longitude")
}

func TestPortFiltering_CalculateRoute_IncludePortsWithNoMatchingPort_FallsBackToRawCoordinates(t *testing.T) {
	engine := b3CreateEquatorEngine(t)
	options := NewOptions()
	options.IncludePorts = true
	options.AppendOriginDestination = true
	options.PortParameters = NewPortParameters()
	options.PortParameters.CountryPol = "ZZ"

	route, err := engine.CalculateRoute(b3NearAaOne, b3NearCcOne, options)
	if err != nil {
		t.Fatalf("CalculateRoute failed: %v", err)
	}
	if route.Properties.PortOrigin != nil {
		t.Fatalf("expected nil PortOrigin, got %v", route.Properties.PortOrigin)
	}
	if route.Properties.PortDest != nil {
		t.Fatalf("expected nil PortDest, got %v", route.Properties.PortDest)
	}
	if route.Geometry == nil || len(route.Geometry.Positions()) == 0 {
		t.Fatal("expected non-empty route geometry")
	}
	almostEqual(t, route.Geometry.Positions()[0][0], 0.1, 1e-9, "first route coordinate longitude")
}

func TestPortFiltering_CalculateRoute_EmbeddedPortsHonourCountryFilters(t *testing.T) {
	paris := Coordinate{Longitude: 2.3522, Latitude: 48.8566}
	newYork := Coordinate{Longitude: -74.0, Latitude: 40.7}
	options := NewOptions()
	options.IncludePorts = true
	options.PortParameters = NewPortParameters()
	options.PortParameters.CountryPol = "BE"
	options.PortParameters.CountryPod = "US"

	route, err := Calculate(paris, newYork, options)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	if route.Properties.PortOrigin == nil || !strings.HasPrefix(route.Properties.PortOrigin.PortCode, "BE") {
		t.Fatalf("expected PortOrigin starting with BE, got %v", route.Properties.PortOrigin)
	}
	if route.Properties.PortDest == nil || !strings.HasPrefix(route.Properties.PortDest.PortCode, "US") {
		t.Fatalf("expected PortDest starting with US, got %v", route.Properties.PortDest)
	}
}

func TestPortFiltering_CalculateRoute_EmbeddedPortsCountryRestrictedOriginServesDischargeCountry(t *testing.T) {
	paris := Coordinate{Longitude: 2.3522, Latitude: 48.8566}
	newYork := Coordinate{Longitude: -74.0, Latitude: 40.7}
	options := NewOptions()
	options.IncludePorts = true
	options.PortParameters = NewPortParameters()
	options.PortParameters.CountryPol = "FR"
	options.PortParameters.CountryPod = "US"
	options.PortParameters.CountryRestricted = true

	route, err := Calculate(paris, newYork, options)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	if route.Properties.PortOrigin == nil || !strings.HasPrefix(route.Properties.PortOrigin.PortCode, "FR") {
		t.Fatalf("expected PortOrigin starting with FR, got %v", route.Properties.PortOrigin)
	}
	if !slices.Contains(route.Properties.PortOrigin.ToCountries, "US") {
		t.Fatalf("expected PortOrigin.ToCountries to contain US, got %v", route.Properties.PortOrigin.ToCountries)
	}
}

// PreferredPortAreaTests

var (
	b3BelgiumShort = []Coordinate{
		{Longitude: 2.54, Latitude: 51.13},
		{Longitude: 4.18, Latitude: 50.03},
		{Longitude: 5.84, Latitude: 49.61},
		{Longitude: 6.41, Latitude: 50.38},
		{Longitude: 5.82, Latitude: 51.12},
		{Longitude: 3.83, Latitude: 51.62},
		{Longitude: 2.54, Latitude: 51.13},
	}
	b3Brussels = Coordinate{Longitude: 4.35, Latitude: 50.85}
	b3Paris    = Coordinate{Longitude: 2.35, Latitude: 48.86}
	b3Tokyo    = Coordinate{Longitude: 139.68, Latitude: 35.78}
)

type b3Decimal struct {
	text string
}

func b3MustPortProps(t *testing.T, portID string, share float64, props map[string]any) *PortProps {
	t.Helper()
	pp, err := NewPortProps(portID, share, props)
	if err != nil {
		t.Fatalf("NewPortProps(%q, %v) failed: %v", portID, share, err)
	}
	return pp
}

func b3MustAreaFeature(t *testing.T, coords []Coordinate, name string, preferredPorts []*PortProps) *AreaFeature {
	t.Helper()
	af, err := NewAreaFeature(coords, name, preferredPorts)
	if err != nil {
		t.Fatalf("NewAreaFeature(%q) failed: %v", name, err)
	}
	return af
}

func TestPreferredPortArea_GetPreferredPorts_PointOutsideStrictArea_ReturnsNothing(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})

	ports, err := db.GetPreferredPorts(b3Paris, []*AreaFeature{area}, 0, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 0 {
		t.Fatalf("expected empty ports, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_NonStrictArea_UsesNearestAreaWithin2000Km(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})

	ports, err := db.GetPreferredPorts(b3Paris, []*AreaFeature{area}, 0, false)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 1 || ports[0].PortCode != "BEANR" {
		t.Fatalf("expected single port BEANR, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_NonStrictArea_IgnoresAreasBeyond2000Km(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})

	ports, err := db.GetPreferredPorts(b3Tokyo, []*AreaFeature{area}, 0, false)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 0 {
		t.Fatalf("expected empty ports, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_NonStrictArea_ChoosesTheCloserOfTwoAreas(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	belgium := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})
	spain := b3MustAreaFeature(
		t,
		[]Coordinate{
			{Longitude: -9.0, Latitude: 36.0},
			{Longitude: 3.0, Latitude: 36.0},
			{Longitude: 3.0, Latitude: 43.5},
			{Longitude: -9.0, Latitude: 43.5},
		},
		"ES",
		[]*PortProps{b3MustPortProps(t, "ESVLC", 1.0, nil)},
	)

	ports, err := db.GetPreferredPorts(b3Paris, []*AreaFeature{spain, belgium}, 0, false)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 1 || ports[0].PortCode != "BEANR" {
		t.Fatalf("expected single port BEANR, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_NestedAreas_UseTheSmallestContainingArea(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	europe := b3MustAreaFeature(
		t,
		[]Coordinate{
			{Longitude: -10.0, Latitude: 35.0},
			{Longitude: 30.0, Latitude: 35.0},
			{Longitude: 30.0, Latitude: 60.0},
			{Longitude: -10.0, Latitude: 60.0},
		},
		"EU",
		[]*PortProps{b3MustPortProps(t, "NLRTM", 1.0, nil)},
	)
	belgium := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})

	ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{europe, belgium}, 0, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 1 || ports[0].PortCode != "BEANR" {
		t.Fatalf("expected single port BEANR, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_AreaWithoutPreferredPorts_ReturnsNothing(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", nil)

	ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 0 {
		t.Fatalf("expected empty ports, got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_SharesAboveOneAreNormalisedAndSortedDescending(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{
		b3MustPortProps(t, "FRLEH", 200, nil),
		b3MustPortProps(t, "BEANR", 250, nil),
	})

	ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 2 || ports[0].PortCode != "BEANR" || ports[1].PortCode != "FRLEH" {
		t.Fatalf("expected [BEANR, FRLEH], got %v", ports)
	}
	if ports[0].Share == nil || ports[1].Share == nil {
		t.Fatal("expected non-nil shares")
	}
	almostEqual(t, *ports[0].Share, 250.0/450.0, 1e-12, "ports[0].Share")
	almostEqual(t, *ports[1].Share, 200.0/450.0, 1e-12, "ports[1].Share")
}

func TestPreferredPortArea_GetPreferredPorts_SharesSummingBelowOneAreKeptAsGiven(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{
		b3MustPortProps(t, "FRLEH", 0.2, nil),
		b3MustPortProps(t, "BEANR", 0.3, nil),
	})

	ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 2 {
		t.Fatalf("expected 2 ports, got %d", len(ports))
	}
	if ports[0].Share == nil || *ports[0].Share != 0.3 {
		t.Fatalf("expected ports[0].Share == 0.3, got %v", ports[0].Share)
	}
	if ports[1].Share == nil || *ports[1].Share != 0.2 {
		t.Fatalf("expected ports[1].Share == 0.2, got %v", ports[1].Share)
	}
}

func TestPreferredPortArea_GetPreferredPorts_TopLimitsTheResultToTheLargestShares(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{
		b3MustPortProps(t, "FRLEH", 1, nil),
		b3MustPortProps(t, "BEANR", 3, nil),
		b3MustPortProps(t, "NLRTM", 2, nil),
	})

	ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 2, true)
	if err != nil {
		t.Fatalf("GetPreferredPorts failed: %v", err)
	}
	if len(ports) != 2 || ports[0].PortCode != "BEANR" || ports[1].PortCode != "NLRTM" {
		t.Fatalf("expected [BEANR, NLRTM], got %v", ports)
	}
}

func TestPreferredPortArea_GetPreferredPorts_OverflowingShares_AreRejected(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{
		b3MustPortProps(t, "FRLEH", math.MaxFloat64, nil),
		b3MustPortProps(t, "BEANR", math.MaxFloat64, nil),
	})

	_, err = db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
	assertErrIs(t, err, ErrInvalidArgument, "'BE' overflow")
}

func TestPreferredPortArea_GetPreferredPorts_UnknownPortWithXyProps_CreatesCustomPort(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}

	cases := []struct {
		name  string
		x     any
		y     any
		wantX float64
		wantY float64
	}{
		{"float64", float64(3.2), float64(51.3), 3.2, 51.3},
		{"float32", float32(3.2), float32(51.3), float64(float32(3.2)), float64(float32(51.3))},
		{"int", int(3), int(51), 3.0, 51.0},
		{"int64", int64(3), int64(51), 3.0, 51.0},
		{"string", "3.2", "51.3", 3.2, 51.3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			props := map[string]any{"x": tc.x, "y": tc.y}
			area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "XXCUS", 1.0, props)})

			ports, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
			if err != nil {
				t.Fatalf("GetPreferredPorts failed: %v", err)
			}
			if len(ports) != 1 {
				t.Fatalf("expected 1 port, got %d", len(ports))
			}
			port := ports[0]
			if port.PortCode != "XXCUS" {
				t.Fatalf("expected PortCode XXCUS, got %q", port.PortCode)
			}
			if port.Name != "XXCUS" {
				t.Fatalf("expected Name XXCUS, got %q", port.Name)
			}
			if port.Share == nil || *port.Share != 1.0 {
				t.Fatalf("expected Share 1.0, got %v", port.Share)
			}
			almostEqual(t, port.Coordinate.Longitude, tc.wantX, 1e-6, "Longitude")
			almostEqual(t, port.Coordinate.Latitude, tc.wantY, 1e-6, "Latitude")
		})
	}
}

func TestPreferredPortArea_GetPreferredPorts_UnknownPortWithoutUsableXy_IsRejected(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}

	cases := []struct {
		name  string
		props map[string]any
	}{
		{"nil", nil},
		{"missing_y", map[string]any{"x": 3.2}},
		{"non_numeric_x", map[string]any{"x": "east", "y": 51.3}},
		{"nil_y", map[string]any{"x": 3.2, "y": nil}},
		{"unsupported_decimal", map[string]any{"x": b3Decimal{"3.2"}, "y": b3Decimal{"51.3"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "XXCUS", 1.0, tc.props)})

			_, err := db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
			assertErrIs(t, err, ErrInvalidArgument, "'XXCUS' in area 'BE' is not in the port list and has no x/y")
		})
	}
}

func TestPreferredPortArea_GetPreferredPorts_CustomPortWithInvalidLatitude_IsRejected(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	props := map[string]any{"x": 3.2, "y": 95.0}
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "XXCUS", 1.0, props)})

	_, err = db.GetPreferredPorts(b3Brussels, []*AreaFeature{area}, 0, true)
	assertErrIs(t, err, ErrInvalidArgument, "Latitude")
}

func TestPreferredPortArea_PortProps_RejectsBlankIdOrNonPositiveShare(t *testing.T) {
	cases := []struct {
		portID string
		share  float64
	}{
		{"", 1.0},
		{"  ", 1.0},
		{"BEANR", 0.0},
		{"BEANR", -1.0},
		{"BEANR", math.NaN()},
		{"BEANR", math.Inf(1)},
	}

	for i, tc := range cases {
		t.Run(fmt.Sprintf("%d_%q_%v", i, tc.portID, tc.share), func(t *testing.T) {
			_, err := NewPortProps(tc.portID, tc.share, nil)
			assertErrIs(t, err, ErrInvalidArgument, "")
		})
	}
}

func TestPreferredPortArea_CalculateRoutes_SharedAreasWithNonStrictMatch_UsePreferredPortsAtBothEnds(t *testing.T) {
	area := b3MustAreaFeature(t, b3BelgiumShort, "BE", []*PortProps{b3MustPortProps(t, "BEANR", 1.0, nil)})
	options := NewOptions()
	options.IncludePorts = true
	options.PortParameters = NewPortParameters()
	options.PortParameters.PortsInAreas = []*AreaFeature{area}
	options.PortParameters.StrictArea = false

	routes, err := CalculateRoutes(b3Paris, b3Tokyo, options)
	if err != nil {
		t.Fatalf("CalculateRoutes failed: %v", err)
	}
	if len(routes) != 1 {
		t.Fatalf("expected 1 route, got %d", len(routes))
	}
	if routes[0].Properties.PortOrigin == nil || routes[0].Properties.PortOrigin.PortCode != "BEANR" {
		t.Fatalf("Paris is outside Belgium but within 2000 km of it: expected PortOrigin BEANR, got %v", routes[0].Properties.PortOrigin)
	}
	if routes[0].Properties.PortDest == nil || routes[0].Properties.PortDest.PortCode == "BEANR" {
		t.Fatalf("Tokyo is too far from Belgium and falls back to its nearest port: expected PortDest != BEANR, got %v", routes[0].Properties.PortDest)
	}
}
