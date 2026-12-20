package traderouter

import (
	"errors"
	"strings"
	"testing"
)

var (
	b5LosAngeles = Coordinate{Longitude: -118.2437, Latitude: 34.0522}
	b5Chicago    = Coordinate{Longitude: -87.6298, Latitude: 41.8781}
	b5London     = Coordinate{Longitude: -0.1278, Latitude: 51.5074}
	b5Felixstowe = Coordinate{Longitude: 1.3108, Latitude: 51.9630}
)

func b5RailLeg(from Coordinate, fromName string, to Coordinate, toName string) *MovementRequest {
	return NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(from, fromName),
		To:   LocationFromCoordinate(to, toName),
		Mode: ModeRail,
		Kind: LegMain,
	})
}

func b5AssertInRange(t *testing.T, got, minVal, maxVal float64, label string) {
	t.Helper()
	if got < minVal || got > maxVal {
		t.Fatalf("%s = %.6f, want in [%.6f, %.6f]", label, got, minVal, maxVal)
	}
}

func b5AssertStrPtr(t *testing.T, got *string, want, label string) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %q", label, want)
	}
	if *got != want {
		t.Fatalf("%s = %q, want %q", label, *got, want)
	}
}

func b5AssertOutOfRangeParam(t *testing.T, err error, wantParam string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ErrOutOfRange for %s, got nil", wantParam)
	}
	if !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange for %s, got %v", wantParam, err)
	}
	var ce *codedError
	if !errors.As(err, &ce) {
		t.Fatalf("expected codedError for %s, got %T (%v)", wantParam, err, err)
	}
	if ce.Param() != wantParam {
		t.Fatalf("error Param() = %q, want %q (err: %v)", ce.Param(), wantParam, err)
	}
}

func TestRailRouting_LegInNorthAmerica_IsRoutedOnTheNarnMainLine(t *testing.T) {
	result, err := DefaultEngine().CalculateMovement(b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago"))
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]
	props := leg.Feature.Properties

	b5AssertStrPtr(t, props.DistanceBasis, "rail_network", "DistanceBasis")
	b5AssertStrPtr(t, props.DistanceSource, "narn", "DistanceSource")
	b5AssertStrPtr(t, props.GeometryBasis, "rail_network", "GeometryBasis")
	if props.DistanceWarning != nil {
		t.Fatalf("DistanceWarning = %q, want nil", *props.DistanceWarning)
	}
	// Los Angeles to Chicago is about 2,800 km in a straight line and about 3,500 km by BNSF's Southern Transcon.
	if props.StraightLineLength == nil {
		t.Fatalf("StraightLineLength = nil, want non-nil")
	}
	b5AssertInRange(t, *props.StraightLineLength, 2780.0, 2820.0, "StraightLineLength")
	b5AssertInRange(t, leg.Length(), 3300.0, 3800.0, "leg.Length()")
	if props.Railroads == nil || len(*props.Railroads) == 0 {
		t.Fatalf("Railroads = %v, want non-empty", props.Railroads)
	}
	hasMajor := false
	for _, mark := range *props.Railroads {
		if mark == "BNSF" || mark == "UP" {
			hasMajor = true
			break
		}
	}
	if !hasMajor {
		t.Fatalf("Railroads = %v, want BNSF or UP", *props.Railroads)
	}
	if leg.Feature.Geometry == nil {
		t.Fatalf("Geometry = nil, want non-nil")
	}
	positions := leg.Feature.Geometry.Positions()
	if len(positions) <= 100 {
		t.Fatalf("len(Positions) = %d, want > 100", len(positions))
	}
	almostEqual(t, positions[0][0], b5LosAngeles.Longitude, 1e-9, "first lon")
	almostEqual(t, positions[len(positions)-1][1], b5Chicago.Latitude, 1e-9, "last lat")
	almostEqual(t, leg.DurationHours(), leg.Length()/80.0, 1e-6, "DurationHours")
}

func TestRailRouting_LegOutsideNorthAmerica_KeepsGreatCircleDistanceWithAWarning(t *testing.T) {
	result, err := DefaultEngine().CalculateMovement(b5RailLeg(b5London, "London", b5Felixstowe, "Felixstowe"))
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]
	props := leg.Feature.Properties

	b5AssertStrPtr(t, props.DistanceBasis, "great_circle", "DistanceBasis")
	if props.Railroads != nil {
		t.Fatalf("Railroads = %v, want nil", *props.Railroads)
	}
	// The warning names the end further from the network.
	if props.DistanceWarning == nil ||
		!strings.Contains(*props.DistanceWarning, "Felixstowe") ||
		!strings.Contains(*props.DistanceWarning, "North American rail network") {
		t.Fatalf("DistanceWarning = %v, want containing Felixstowe and North American rail network", props.DistanceWarning)
	}
	b5AssertInRange(t, leg.Length(), 100.0, 130.0, "leg.Length()")
}

func TestRailRouting_ListedLegOutsideTheNetworkCountries_SaysSoRatherThanMeasuringToTheNetwork(t *testing.T) {
	from, err := LocationFromCode("DEDUI")
	if err != nil {
		t.Fatalf("LocationFromCode(DEDUI) failed: %v", err)
	}
	to, err := LocationFromCode("NLRTM")
	if err != nil {
		t.Fatalf("LocationFromCode(NLRTM) failed: %v", err)
	}
	request := NewMovementRequest(&MovementLeg{From: from, To: to, Mode: ModeRail, Kind: LegMain})

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]
	props := leg.Feature.Properties

	b5AssertStrPtr(t, props.DistanceBasis, "great_circle", "DistanceBasis")
	if props.DistanceWarning == nil {
		t.Fatalf("DistanceWarning = nil, want non-nil")
	}
	warn := *props.DistanceWarning
	const wantPrefix = "DEDUI to NLRTM is outside the United States, Canada and Mexico, the only countries the embedded rail network covers."
	if !strings.HasPrefix(warn, wantPrefix) {
		t.Fatalf("DistanceWarning = %q, want prefix %q", warn, wantPrefix)
	}
	if !strings.Contains(warn, "straight-line lower bound") {
		t.Fatalf("DistanceWarning = %q, want containing 'straight-line lower bound'", warn)
	}
	if !strings.Contains(warn, "MovementRequest.RailRouteOverrides") {
		t.Fatalf("DistanceWarning = %q, want containing 'MovementRequest.RailRouteOverrides'", warn)
	}
	if strings.Contains(warn, "km from the nearest main line") {
		t.Fatalf("DistanceWarning = %q, should not contain 'km from the nearest main line'", warn)
	}
	b5AssertInRange(t, leg.Length(), 160.0, 170.0, "leg.Length()")
}

func TestRailRouting_EndBeyondTheSnapDistance_KeepsGreatCircleDistance(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	request.RailNetworkSnapKm = 0.0

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "great_circle", "DistanceBasis")
	if leg.Feature.Properties.DistanceWarning == nil ||
		!strings.Contains(*leg.Feature.Properties.DistanceWarning, "beyond the 0 km limit") {
		t.Fatalf("DistanceWarning = %v, want containing 'beyond the 0 km limit'", leg.Feature.Properties.DistanceWarning)
	}
}

func TestRailRouting_GreatCircleOnly_DoesNotUseTheNetwork(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	request.RailRoutingMode = RailRoutingGreatCircleOnly

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "great_circle", "DistanceBasis")
	if leg.Feature.Properties.DistanceWarning != nil {
		t.Fatalf("DistanceWarning = %q, want nil", *leg.Feature.Properties.DistanceWarning)
	}
	b5AssertInRange(t, leg.Length(), 2780.0, 2820.0, "leg.Length()")
}

func TestRailRouting_NegativeSnapDistance_IsRejected(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	request.RailNetworkSnapKm = -1.0

	_, err := DefaultEngine().CalculateMovement(request)
	b5AssertOutOfRangeParam(t, err, "RailNetworkSnapKm")
}

func TestRailRouting_SuppliedRouteOverridesGreatCircleAndDrivesEmissions(t *testing.T) {
	legs, err := ParseMovement("DEHAM to CZPRG Rail")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.CargoTonnes = f64Ptr(20.0)
	request.RailRouteOverrides[1] = &SuppliedRoute{DistanceKm: 640.0, Source: "rail-planner"}

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	rail := result.Legs[0]
	props := rail.Feature.Properties

	if rail.Length() != 640.0 {
		t.Fatalf("Length = %v, want 640.0", rail.Length())
	}
	almostEqual(t, rail.DurationHours(), 640.0/80.0, 1e-9, "DurationHours")
	almostEqual(t, rail.Co2eKgPerTonne(), 19.648, 1e-9, "Co2eKgPerTonne")
	if rail.Co2eKg() == nil {
		t.Fatalf("Co2eKg = nil, want 392.96")
	}
	almostEqual(t, *rail.Co2eKg(), 392.96, 1e-9, "Co2eKg")
	b5AssertStrPtr(t, props.DistanceBasis, "supplied", "DistanceBasis")
	b5AssertStrPtr(t, props.DistanceSource, "rail-planner", "DistanceSource")
	if props.DistanceWarning != nil {
		t.Fatalf("DistanceWarning = %q, want nil", *props.DistanceWarning)
	}
	b5AssertStrPtr(t, props.DurationBasis, "assumed_speed", "DurationBasis")
	b5AssertStrPtr(t, props.GeometryBasis, "great_circle", "GeometryBasis")
	if props.StraightLineLength == nil {
		t.Fatalf("StraightLineLength = nil, want non-nil")
	}
	b5AssertInRange(t, *props.StraightLineLength, 480.0, 500.0, "StraightLineLength")
}

func TestRailRouting_SuppliedDurationAndGeometryAreUsedAsGiven(t *testing.T) {
	berlin := Coordinate{Longitude: 13.4, Latitude: 52.5}
	legs, err := ParseMovement("DEHAM to CZPRG Rail")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.RailRouteOverrides[1] = &SuppliedRoute{
		DistanceKm:    660.0,
		DurationHours: f64Ptr(14.0),
		Geometry:      []Coordinate{{Longitude: 10.0, Latitude: 53.55}, berlin},
		Source:        "rail-planner",
	}

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	rail := result.Legs[0]

	if rail.DurationHours() != 14.0 {
		t.Fatalf("DurationHours = %v, want 14.0", rail.DurationHours())
	}
	b5AssertStrPtr(t, rail.Feature.Properties.DurationBasis, "supplied", "DurationBasis")
	b5AssertStrPtr(t, rail.Feature.Properties.GeometryBasis, "supplied", "GeometryBasis")
	positions := rail.Feature.Geometry.Positions()
	if len(positions) != 4 {
		t.Fatalf("len(Positions) = %d, want 4", len(positions))
	}
	almostEqual(t, positions[0][0], rail.From.Coordinate.Longitude, 1e-9, "positions[0][0]")
	almostEqual(t, positions[2][0], berlin.Longitude, 1e-9, "positions[2][0]")
	almostEqual(t, positions[2][1], berlin.Latitude, 1e-9, "positions[2][1]")
	almostEqual(t, positions[len(positions)-1][1], rail.To.Coordinate.Latitude, 1e-9, "positions[last][1]")
}

func TestRailRouting_SuppliedRouteTakesPrecedenceOverTheNetwork(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	request.RailRouteOverrides[1] = &SuppliedRoute{DistanceKm: 3600.0, Source: "rail-planner"}

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	if leg.Length() != 3600.0 {
		t.Fatalf("Length = %v, want 3600.0", leg.Length())
	}
	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "supplied", "DistanceBasis")
	if leg.Feature.Properties.Railroads != nil {
		t.Fatalf("Railroads = %v, want nil", *leg.Feature.Properties.Railroads)
	}
}

func TestRailRouting_OverrideAppliesOnlyToItsSequence(t *testing.T) {
	legs, err := ParseMovement("DEHAM to CZPRG Rail\nCZPRG to DEDUI Rail")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.RailRouteOverrides[2] = &SuppliedRoute{DistanceKm: 700.0, Source: "rail-planner"}

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 2 {
		t.Fatalf("len(Legs) = %d, want 2", len(result.Legs))
	}

	b5AssertStrPtr(t, result.Legs[0].Feature.Properties.DistanceBasis, "great_circle", "leg[0] DistanceBasis")
	b5AssertStrPtr(t, result.Legs[1].Feature.Properties.DistanceBasis, "supplied", "leg[1] DistanceBasis")
	if result.Legs[1].Length() != 700.0 {
		t.Fatalf("leg[1].Length() = %v, want 700.0", result.Legs[1].Length())
	}
}

func TestRailRouting_NorthAmericanNetworkLegUsesTheUsAverageFactor(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	request.CargoTonnes = f64Ptr(12.0)

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "rail_network", "DistanceBasis")
	if leg.Co2eGramsPerTonneKm() != 16.1 {
		t.Fatalf("Co2eGramsPerTonneKm = %v, want 16.1", leg.Co2eGramsPerTonneKm())
	}
	almostEqual(t, leg.Co2eKgPerTonne(), 16.1*leg.Length()/1000.0, 1e-9, "Co2eKgPerTonne")
	if leg.Co2eKg() == nil {
		t.Fatalf("Co2eKg = nil, want non-nil")
	}
	almostEqual(t, *leg.Co2eKg(), 16.1*leg.Length()/1000.0*12.0, 1e-9, "Co2eKg")
}

func TestRailRouting_NorthAmericanFactorAppliesToSuppliedAndGreatCircleLegs(t *testing.T) {
	supplied := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	supplied.RailRouteOverrides[1] = &SuppliedRoute{DistanceKm: 3600.0, Source: "rail-planner"}
	greatCircle := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	greatCircle.RailRoutingMode = RailRoutingGreatCircleOnly

	suppliedRes, err := DefaultEngine().CalculateMovement(supplied)
	if err != nil {
		t.Fatalf("CalculateMovement(supplied) failed: %v", err)
	}
	if suppliedRes.Legs[0].Co2eGramsPerTonneKm() != 16.1 {
		t.Fatalf("supplied Co2eGramsPerTonneKm = %v, want 16.1", suppliedRes.Legs[0].Co2eGramsPerTonneKm())
	}

	gcRes, err := DefaultEngine().CalculateMovement(greatCircle)
	if err != nil {
		t.Fatalf("CalculateMovement(greatCircle) failed: %v", err)
	}
	if gcRes.Legs[0].Co2eGramsPerTonneKm() != 16.1 {
		t.Fatalf("greatCircle Co2eGramsPerTonneKm = %v, want 16.1", gcRes.Legs[0].Co2eGramsPerTonneKm())
	}
}

func TestRailRouting_LegOutsideNorthAmericaKeepsTheEuropeanDieselFactor(t *testing.T) {
	result, err := DefaultEngine().CalculateMovement(b5RailLeg(b5London, "London", b5Felixstowe, "Felixstowe"))
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	if result.Legs[0].Co2eGramsPerTonneKm() != 30.7 {
		t.Fatalf("Co2eGramsPerTonneKm = %v, want 30.7", result.Legs[0].Co2eGramsPerTonneKm())
	}
}

func TestRailRouting_NorthAmericanFactorCanBeOverridden(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	emissions := GlecDefaults()
	emissions.RailNorthAmericaGramsPerTonneKm = 20.0
	request.Emissions = emissions

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if result.Legs[0].Co2eGramsPerTonneKm() != 20.0 {
		t.Fatalf("Co2eGramsPerTonneKm = %v, want 20.0", result.Legs[0].Co2eGramsPerTonneKm())
	}
}

func TestRailRouting_NegativeNorthAmericanFactor_IsRejected(t *testing.T) {
	request := b5RailLeg(b5LosAngeles, "Los Angeles", b5Chicago, "Chicago")
	emissions := GlecDefaults()
	emissions.RailNorthAmericaGramsPerTonneKm = -1.0
	request.Emissions = emissions

	_, err := DefaultEngine().CalculateMovement(request)
	b5AssertOutOfRangeParam(t, err, "RailNorthAmericaGramsPerTonneKm")
}

func TestRailRouting_RailGraph_HoldsTheConnectedMainLine(t *testing.T) {
	graph, err := DefaultEngine().RailGraph()
	if err != nil {
		t.Fatalf("DefaultEngine().RailGraph() failed: %v", err)
	}

	if !graph.IsReadOnly() {
		t.Fatalf("RailGraph.IsReadOnly() = false, want true")
	}
	if graph.NodeCount() <= 10_000 {
		t.Fatalf("RailGraph.NodeCount() = %d, want > 10000", graph.NodeCount())
	}
	losAngeles, err := graph.FindNearestNode(b5LosAngeles)
	if err != nil {
		t.Fatalf("FindNearestNode(LosAngeles) failed: %v", err)
	}
	nodeCoord, err := graph.GetCoordinate(losAngeles)
	if err != nil {
		t.Fatalf("GetCoordinate(%d) failed: %v", losAngeles, err)
	}
	distKm, err := DistanceKm(b5LosAngeles, nodeCoord)
	if err != nil {
		t.Fatalf("DistanceKm failed: %v", err)
	}
	if distKm >= 10.0 {
		t.Fatalf("DistanceKm(LosAngeles, nearestNode) = %.3f, want < 10.0", distKm)
	}
}
