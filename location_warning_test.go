package traderouter

import (
	"errors"
	"math"
	"strings"
	"testing"
)

var (
	b7LocShenzhenCity = Coordinate{Longitude: 114.06, Latitude: 22.54}
	b7LocAlps         = Coordinate{Longitude: 10.0, Latitude: 46.5}
	b7LocPlaceholder  = Coordinate{Longitude: 0.0, Latitude: 0.0}
)

func b7MustLocCode(t *testing.T, code string) Location {
	t.Helper()
	loc, err := LocationFromCode(code)
	if err != nil {
		t.Fatalf("LocationFromCode(%q) failed: %v", code, err)
	}
	return loc
}

func b7MustLocCodeCoord(t *testing.T, code string, coord Coordinate, name string) Location {
	t.Helper()
	loc, err := LocationFromCodeAndCoord(code, coord, name)
	if err != nil {
		t.Fatalf("LocationFromCodeAndCoord(%q) failed: %v", code, err)
	}
	return loc
}

func b7LocPickup(t *testing.T, pickup Location) *MovementRequest {
	t.Helper()
	req := NewMovementRequest(
		&MovementLeg{From: pickup, To: b7MustLocCode(t, "CNSHG"), Mode: ModeRoad, Kind: LegPickup},
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "SGSIN"), Mode: ModeSea, Kind: LegMain},
	)
	req.RoadRoutingMode = RoadRoutingEstimateOnly
	return req
}

func b7LocFirstLeg(t *testing.T, req *MovementRequest) *LegResult {
	t.Helper()
	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	return res.Legs[0]
}

func TestLocationWarning_CoordinatesNearTheCode_CarryNoLocationWarning(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocShenzhenCity, "")))

	if leg.Feature.Properties.LocationWarning != nil {
		t.Fatalf("LocationWarning = %q, want nil", *leg.Feature.Properties.LocationWarning)
	}
	if leg.From.Coordinate != b7LocShenzhenCity {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocShenzhenCity)
	}
}

func TestLocationWarning_CoordinatesFarFromTheCode_AreUsedWithALocationWarning(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, "")))

	if leg.From.Coordinate != b7LocAlps {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocAlps)
	}
	if leg.From.Label() != "CNSZX" {
		t.Fatalf("From.Label() = %q, want CNSZX", leg.From.Label())
	}
	lw := leg.Feature.Properties.LocationWarning
	if lw == nil ||
		!strings.HasPrefix(*lw, "Coordinates given for CNSZX lie ") ||
		!strings.Contains(*lw, "km from its listed position") ||
		!strings.Contains(*lw, "beyond the 50 km tolerance") {
		t.Fatalf("unexpected LocationWarning: %v", lw)
	}
}

func TestLocationWarning_LocationWarning_IsPrintedInTheTextReport(t *testing.T) {
	res, err := DefaultEngine().CalculateMovement(b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, "")))
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	text := res.ToText(true)

	if !strings.Contains(text, "Leg 1 location = Coordinates given for CNSZX lie ") {
		t.Fatalf("expected Leg 1 location warning in text:\n%s", text)
	}
	if strings.Contains(text, "Leg 2 location") {
		t.Fatalf("did not expect Leg 2 location warning in text:\n%s", text)
	}
}

func TestLocationWarning_CoordinateCheck_CanBeTurnedOff(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, ""))
	req.CoordinateCodeToleranceKm = math.Inf(1)

	if lw := b7LocFirstLeg(t, req).Feature.Properties.LocationWarning; lw != nil {
		t.Fatalf("LocationWarning = %q, want nil", *lw)
	}
}

func TestLocationWarning_CoordinateCheck_UsesTheConfiguredTolerance(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, ""))
	req.CoordinateCodeToleranceKm = 20000.0

	if lw := b7LocFirstLeg(t, req).Feature.Properties.LocationWarning; lw != nil {
		t.Fatalf("LocationWarning = %q, want nil", *lw)
	}
}

func TestLocationWarning_CustomCodeWithCoordinates_IsNotChecked(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, b7MustLocCodeCoord(t, "SITE1", b7LocShenzhenCity, "")))

	if leg.Feature.Properties.LocationWarning != nil {
		t.Fatalf("LocationWarning = %q, want nil", *leg.Feature.Properties.LocationWarning)
	}
	if leg.From.Coordinate != b7LocShenzhenCity {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocShenzhenCity)
	}
}

func TestLocationWarning_PlaceholderCoordinatesWithACode_AreIgnoredInFavourOfTheCode(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocPlaceholder, "Customer site")))

	listed, err := DefaultEngine().Locate("CNSZX")
	if err != nil {
		t.Fatalf("Locate(CNSZX) failed: %v", err)
	}
	if leg.From.Coordinate != listed.Coordinate {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, listed.Coordinate)
	}
	if leg.From.Name != "Customer site" {
		t.Fatalf("From.Name = %q, want Customer site", leg.From.Name)
	}
	want := "Coordinates (0, 0) given for CNSZX are a placeholder and were ignored; the code's own position was used."
	if leg.Feature.Properties.LocationWarning == nil || *leg.Feature.Properties.LocationWarning != want {
		t.Fatalf("LocationWarning = %v, want %q", leg.Feature.Properties.LocationWarning, want)
	}
	// The road leg is estimated from Shenzhen, not from the Atlantic.
	if leg.Length() >= 2000.0 {
		t.Fatalf("leg.Length() = %v, want < 2000.0", leg.Length())
	}
}

func TestLocationWarning_PlaceholderCoordinatesWithoutACode_AreUsedWithAWarning(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, LocationFromCoordinate(b7LocPlaceholder, "Customer site")))

	if leg.From.Coordinate != b7LocPlaceholder {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocPlaceholder)
	}
	want := "Coordinates (0, 0) given for Customer site are usually a placeholder for a missing position; they were used as given."
	if leg.Feature.Properties.LocationWarning == nil || *leg.Feature.Properties.LocationWarning != want {
		t.Fatalf("LocationWarning = %v, want %q", leg.Feature.Properties.LocationWarning, want)
	}
}

func TestLocationWarning_PlaceholderCoordinatesWithAnUnknownCode_AreUsedWithAWarning(t *testing.T) {
	leg := b7LocFirstLeg(t, b7LocPickup(t, b7MustLocCodeCoord(t, "ZZZZZ", b7LocPlaceholder, "")))

	if leg.From.Coordinate != b7LocPlaceholder {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocPlaceholder)
	}
	if leg.From.Label() != "ZZZZZ" {
		t.Fatalf("From.Label() = %q, want ZZZZZ", leg.From.Label())
	}
	wantPrefix := "Coordinates (0, 0) given for ZZZZZ are usually a placeholder, but ZZZZZ has no listed position"
	if leg.Feature.Properties.LocationWarning == nil || !strings.HasPrefix(*leg.Feature.Properties.LocationWarning, wantPrefix) {
		t.Fatalf("LocationWarning = %v, want prefix %q", leg.Feature.Properties.LocationWarning, wantPrefix)
	}
}

func TestLocationWarning_PlaceholderCoordinateOverride_IsIgnoredWithAWarning(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCode(t, "CNSZX"))
	req.Coordinates["CNSZX"] = b7LocPlaceholder

	leg := b7LocFirstLeg(t, req)

	listed, err := DefaultEngine().Locate("CNSZX")
	if err != nil {
		t.Fatalf("Locate(CNSZX) failed: %v", err)
	}
	if leg.From.Coordinate != listed.Coordinate {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, listed.Coordinate)
	}
	if leg.Feature.Properties.LocationWarning == nil || !strings.Contains(*leg.Feature.Properties.LocationWarning, "MovementRequest.Coordinates gives (0, 0) for CNSZX") {
		t.Fatalf("LocationWarning = %v, want substring 'MovementRequest.Coordinates gives (0, 0) for CNSZX'", leg.Feature.Properties.LocationWarning)
	}
}

func TestLocationWarning_PlaceholderOverrideForAnUnknownCode_IsUsedAsGivenWithAWarning(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCode(t, "SITE1"))
	req.Coordinates["SITE1"] = b7LocPlaceholder

	leg := b7LocFirstLeg(t, req)

	if leg.From.Coordinate != b7LocPlaceholder {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocPlaceholder)
	}
	want := "MovementRequest.Coordinates gives (0, 0) for SITE1, usually a placeholder, but SITE1 has no listed position to use instead, so it was used as given."
	if leg.Feature.Properties.LocationWarning == nil || *leg.Feature.Properties.LocationWarning != want {
		t.Fatalf("LocationWarning = %v, want %q", leg.Feature.Properties.LocationWarning, want)
	}
}

func TestLocationWarning_PlaceholderCoordinatesWithAnOverride_UseTheOverrideAndSaySo(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocPlaceholder, ""))
	req.Coordinates["CNSZX"] = b7LocShenzhenCity

	leg := b7LocFirstLeg(t, req)

	if leg.From.Coordinate != b7LocShenzhenCity {
		t.Fatalf("From.Coordinate = %v, want %v", leg.From.Coordinate, b7LocShenzhenCity)
	}
	want := "Coordinates (0, 0) given for CNSZX are a placeholder and were ignored; its position in MovementRequest.Coordinates was used."
	if leg.Feature.Properties.LocationWarning == nil || *leg.Feature.Properties.LocationWarning != want {
		t.Fatalf("LocationWarning = %v, want %q", leg.Feature.Properties.LocationWarning, want)
	}
}

func TestLocationWarning_CoordinatesNearTheOverride_CarryNoWarningEvenFarFromTheListedPosition(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, ""))
	req.Coordinates["CNSZX"] = Coordinate{Longitude: 10.01, Latitude: 46.51}

	if lw := b7LocFirstLeg(t, req).Feature.Properties.LocationWarning; lw != nil {
		t.Fatalf("LocationWarning = %q, want nil", *lw)
	}
}

func TestLocationWarning_CoordinatesFarFromTheOverride_AreComparedWithTheOverride(t *testing.T) {
	req := b7LocPickup(t, b7MustLocCodeCoord(t, "CNSZX", b7LocAlps, ""))
	req.Coordinates["CNSZX"] = b7LocShenzhenCity

	lw := b7LocFirstLeg(t, req).Feature.Properties.LocationWarning
	if lw == nil ||
		!strings.HasPrefix(*lw, "Coordinates given for CNSZX lie ") ||
		!strings.Contains(*lw, "km from its position in MovementRequest.Coordinates") {
		t.Fatalf("unexpected LocationWarning: %v", lw)
	}
}

func TestLocationWarning_SharedStop_CarriesTheWarningOnBothLegs(t *testing.T) {
	dock := b7MustLocCodeCoord(t, "CNSHG", b7LocAlps, "")
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "CNSZX"), To: dock, Mode: ModeRoad, Kind: LegPickup},
		&MovementLeg{From: dock, To: b7MustLocCode(t, "CNSZX"), Mode: ModeRoad, Kind: LegDelivery},
	)

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	legs := res.Legs
	if legs[0].Feature.Properties.LocationWarning == nil || !strings.HasPrefix(*legs[0].Feature.Properties.LocationWarning, "Coordinates given for CNSHG lie ") {
		t.Fatalf("legs[0] LocationWarning = %v", legs[0].Feature.Properties.LocationWarning)
	}
	if legs[1].Feature.Properties.LocationWarning == nil || *legs[1].Feature.Properties.LocationWarning != *legs[0].Feature.Properties.LocationWarning {
		t.Fatalf("legs[1] LocationWarning = %v, want %q", legs[1].Feature.Properties.LocationWarning, *legs[0].Feature.Properties.LocationWarning)
	}
}

func TestLocationWarning_SamePlaceRoadLeg_NeedsNoConfiguredRoadSpeed(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "CNSHG"), Mode: ModeRoad, Kind: LegPickup},
	)
	req.RoadDurationMode = RoadDurationRouteDurationWhenAvailable
	delete(req.SpeedsKmh, ModeRoad)

	leg := b7LocFirstLeg(t, req)
	if leg.Length() != 0.0 {
		t.Fatalf("leg.Length() = %v, want 0.0", leg.Length())
	}
	if leg.DurationHours() != 0.0 {
		t.Fatalf("leg.DurationHours() = %v, want 0.0", leg.DurationHours())
	}
}

func TestLocationWarning_SamePlaceholderAtBothEnds_IsReportedOnce(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{
			From: b7MustLocCodeCoord(t, "CNSHG", b7LocPlaceholder, ""),
			To:   b7MustLocCodeCoord(t, "CNSHG", b7LocPlaceholder, ""),
			Mode: ModeRoad,
			Kind: LegPickup,
		},
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "SGSIN"), Mode: ModeSea, Kind: LegMain},
	)

	want := "Coordinates (0, 0) given for CNSHG are a placeholder and were ignored; the code's own position was used."
	lw := b7LocFirstLeg(t, req).Feature.Properties.LocationWarning
	if lw == nil || *lw != want {
		t.Fatalf("LocationWarning = %v, want %q", lw, want)
	}
}

func TestLocationWarning_InvalidTolerance_IsRejected(t *testing.T) {
	cases := []struct {
		name      string
		tolerance float64
	}{
		{"negative", -1.0},
		{"nan", math.NaN()},
		{"neg_inf", math.Inf(-1)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := b7LocPickup(t, b7MustLocCode(t, "CNSZX"))
			req.CoordinateCodeToleranceKm = tc.tolerance

			_, err := DefaultEngine().CalculateMovement(req)
			if !errors.Is(err, ErrOutOfRange) {
				t.Fatalf("expected ErrOutOfRange, got %v", err)
			}
		})
	}
}

func TestLocationWarning_SamePlaceRoadLeg_IsExactlyZeroWithoutAnEstimateWarning(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "CNSHG"), Mode: ModeRoad, Kind: LegPickup},
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "SGSIN"), Mode: ModeSea, Kind: LegMain},
	)
	// No provider is configured, so a leg that needed routing would return an error.
	req.RoadRoutingMode = RoadRoutingRequireNetwork

	leg := b7LocFirstLeg(t, req)
	if leg.Length() != 0.0 {
		t.Fatalf("leg.Length() = %v, want 0.0", leg.Length())
	}
	if leg.DurationHours() != 0.0 {
		t.Fatalf("leg.DurationHours() = %v, want 0.0", leg.DurationHours())
	}
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "great_circle" {
		t.Fatalf("DistanceBasis = %v, want great_circle", leg.Feature.Properties.DistanceBasis)
	}
	if leg.Feature.Properties.DistanceWarning != nil {
		t.Fatalf("DistanceWarning = %q, want nil", *leg.Feature.Properties.DistanceWarning)
	}
	if leg.Feature.Properties.LocationWarning != nil {
		t.Fatalf("LocationWarning = %q, want nil", *leg.Feature.Properties.LocationWarning)
	}
}

func TestLocationWarning_SuppliedRoadRoute_StillWinsForASamePlaceLeg(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "CNSHG"), To: b7MustLocCode(t, "CNSHG"), Mode: ModeRoad, Kind: LegPickup},
	)
	req.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 12.0, Source: "yard"}

	leg := b7LocFirstLeg(t, req)
	if leg.Length() != 12.0 {
		t.Fatalf("leg.Length() = %v, want 12.0", leg.Length())
	}
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "supplied" {
		t.Fatalf("DistanceBasis = %v, want supplied", leg.Feature.Properties.DistanceBasis)
	}
}

func TestLocationWarning_SamePlaceRailLeg_IsExactlyZeroWithoutAWarning(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "DEDUI"), To: b7MustLocCode(t, "DEDUI"), Mode: ModeRail},
	)

	leg := b7LocFirstLeg(t, req)
	if leg.Length() != 0.0 {
		t.Fatalf("leg.Length() = %v, want 0.0", leg.Length())
	}
	if leg.Feature.Properties.DistanceWarning != nil {
		t.Fatalf("DistanceWarning = %q, want nil", *leg.Feature.Properties.DistanceWarning)
	}
}
