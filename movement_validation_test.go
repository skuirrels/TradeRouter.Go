package traderouter

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

var (
	b7ValInland    = Coordinate{Longitude: 1.0, Latitude: 52.0}
	b7ValQuay      = Coordinate{Longitude: 1.35, Latitude: 51.96}
	b7ValFarQuay   = Coordinate{Longitude: 4.5, Latitude: 51.9}
	b7ValWarehouse = Coordinate{Longitude: 4.8, Latitude: 52.1}
)

func b7CreateValidRequest() *MovementRequest {
	return NewMovementRequest(
		&MovementLeg{From: LocationFromCoordinate(b7ValInland, ""), To: LocationFromCoordinate(b7ValQuay, ""), Mode: ModeRoad, Kind: LegPickup},
		&MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: ModeSea, Kind: LegMain},
		&MovementLeg{From: LocationFromCoordinate(b7ValFarQuay, ""), To: LocationFromCoordinate(b7ValWarehouse, ""), Mode: ModeRoad, Kind: LegDelivery},
	)
}

func b7CreateProviderRequest(t *testing.T, result *RoadRouteResult, mode RoadRoutingMode) *MovementRequest {
	t.Helper()
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.RoadRouteProvider = &funcRoadProvider{
		fn: func(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
			return result, nil
		},
	}
	req.RoadRoutingMode = mode
	return req
}

func TestMovementValidation_CalculateMovement_RejectsInvalidRequest(t *testing.T) {
	cases := []struct {
		name           string
		mutate         func(*MovementRequest)
		expectedPrefix string
	}{
		{"no legs", func(r *MovementRequest) { r.Legs = nil }, "A movement needs at least one leg."},
		{"null emissions", func(r *MovementRequest) { r.Emissions = nil }, "Movement emissions cannot be null."},
		{"null estimator", func(r *MovementRequest) { r.RoadDistanceEstimator = nil }, "Movement road-distance estimator cannot be null."},
		{"unknown routing mode", func(r *MovementRequest) { r.RoadRoutingMode = RoadRoutingMode(99) }, "Movement road-routing mode is unknown."},
		{"negative dwell", func(r *MovementRequest) { r.PortDwellHours = -1.0 }, "Port dwell must be finite and non-negative."},
		{"NaN dwell", func(r *MovementRequest) { r.PortDwellHours = math.NaN() }, "Port dwell must be finite and non-negative."},
		{"unsupported speed mode", func(r *MovementRequest) { r.SpeedsKmh[TransportMode(99)] = 10.0 }, "SpeedsKmh contains unsupported mode '99'."},
		{"zero road speed", func(r *MovementRequest) { r.SpeedsKmh[ModeRoad] = 0.0 }, "Speed for Road must be finite and positive."},
		{"infinite air speed", func(r *MovementRequest) { r.SpeedsKmh[ModeAir] = math.Inf(1) }, "Speed for Air must be finite and positive."},
		{"unknown leg mode", func(r *MovementRequest) {
			r.Legs[1] = &MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: TransportMode(99)}
		}, "Movement leg 2 has an unknown transport mode."},
		{"unknown leg kind", func(r *MovementRequest) {
			r.Legs[1] = &MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: ModeSea, Kind: LegKind(99)}
		}, "Movement leg 2 has an unknown leg or waypoint kind."},
		{"unknown waypoint kind", func(r *MovementRequest) {
			r.Legs[1] = &MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: ModeSea, FromKind: WaypointKind(99)}
		}, "Movement leg 2 has an unknown leg or waypoint kind."},
		{"pickup after main carriage", func(r *MovementRequest) {
			r.Legs[2] = &MovementLeg{From: LocationFromCoordinate(b7ValFarQuay, ""), To: LocationFromCoordinate(b7ValWarehouse, ""), Mode: ModeRoad, Kind: LegPickup}
		}, "Pickup leg 3 must come before every main-carriage and delivery leg."},
		{"delivery before main carriage", func(r *MovementRequest) {
			r.Legs[0] = &MovementLeg{From: LocationFromCoordinate(b7ValInland, ""), To: LocationFromCoordinate(b7ValQuay, ""), Mode: ModeRoad, Kind: LegDelivery}
		}, "Delivery leg 1 must come after every pickup and main-carriage leg."},
		{"run on main carriage", func(r *MovementRequest) {
			r.Legs[1] = &MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: ModeSea, Run: strPtr("A")}
		}, "Main-carriage leg 2 cannot belong to a run"},
		{"stop cargo on main carriage", func(r *MovementRequest) {
			r.Legs[1] = &MovementLeg{From: LocationFromCoordinate(b7ValQuay, ""), To: LocationFromCoordinate(b7ValFarQuay, ""), Mode: ModeSea, StopKg: f64Ptr(10)}
		}, "Main-carriage leg 2 cannot carry stop cargo"},
		{"blank run name", func(r *MovementRequest) {
			r.Legs[0] = &MovementLeg{From: LocationFromCoordinate(b7ValInland, ""), To: LocationFromCoordinate(b7ValQuay, ""), Mode: ModeRoad, Kind: LegPickup, Run: strPtr(" ")}
		}, "Movement leg 1 has a blank run name."},
		{"zero stop weight", func(r *MovementRequest) {
			r.Legs[0] = &MovementLeg{From: LocationFromCoordinate(b7ValInland, ""), To: LocationFromCoordinate(b7ValQuay, ""), Mode: ModeRoad, Kind: LegPickup, StopKg: f64Ptr(0)}
		}, "Stop weight on movement leg 1 must be finite and positive."},
		{"NaN stop TEU", func(r *MovementRequest) {
			r.Legs[2] = &MovementLeg{From: LocationFromCoordinate(b7ValFarQuay, ""), To: LocationFromCoordinate(b7ValWarehouse, ""), Mode: ModeRoad, Kind: LegDelivery, StopTeu: f64Ptr(math.NaN())}
		}, "Stop TEU count on movement leg 3 must be finite and positive."},
		{"blank coordinate key", func(r *MovementRequest) { r.Coordinates[" "] = b7ValInland }, "Movement coordinate keys cannot be blank."},
		{"invalid coordinate value", func(r *MovementRequest) { r.Coordinates["XXAAA"] = Coordinate{Longitude: 0, Latitude: 95} }, "Latitude must be between -90 and 90 degrees."},
		{"override sequence zero", func(r *MovementRequest) { r.RoadRouteOverrides[0] = &SuppliedRoute{DistanceKm: 10, Source: "caller"} }, "Road route override sequence 0 is outside the movement's leg range."},
		{"override sequence past end", func(r *MovementRequest) { r.RoadRouteOverrides[4] = &SuppliedRoute{DistanceKm: 10, Source: "caller"} }, "Road route override sequence 4 is outside the movement's leg range."},
		{"override on sea leg", func(r *MovementRequest) { r.RoadRouteOverrides[2] = &SuppliedRoute{DistanceKm: 10, Source: "caller"} }, "Road route override sequence 2 does not refer to a road leg."},
		{"null override", func(r *MovementRequest) { r.RoadRouteOverrides[1] = nil }, "Road route override sequence 1 is null."},
		{"NaN override distance", func(r *MovementRequest) {
			r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: math.NaN(), Source: "caller"}
		}, "Road route override sequence 1 has an invalid distance."},
		{"negative override distance", func(r *MovementRequest) { r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: -1, Source: "caller"} }, "Road route override sequence 1 has an invalid distance."},
		{"negative override duration", func(r *MovementRequest) {
			r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10, DurationHours: f64Ptr(-1), Source: "caller"}
		}, "Road route override sequence 1 has an invalid duration."},
		{"zero override duration", func(r *MovementRequest) {
			r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10, DurationHours: f64Ptr(0), Source: "caller"}
		}, "Road route override sequence 1 has a non-positive duration for a non-zero distance."},
		{"blank override source", func(r *MovementRequest) { r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10, Source: " "} }, "Road route override sequence 1 has a blank source."},
		{"single-point override geometry", func(r *MovementRequest) {
			r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10, Geometry: []Coordinate{b7ValInland}, Source: "caller"}
		}, "Road route override sequence 1 geometry needs at least two positions."},
		{"invalid override geometry", func(r *MovementRequest) {
			r.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10, Geometry: []Coordinate{b7ValInland, {Longitude: 1, Latitude: 95}}, Source: "caller"}
		}, "Latitude must be between -90 and 90 degrees."},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := b7CreateValidRequest()
			tc.mutate(req)

			_, err := DefaultEngine().CalculateMovement(req)
			if err == nil {
				t.Fatalf("expected error starting with %q, got nil", tc.expectedPrefix)
			}
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), tc.expectedPrefix) {
				t.Fatalf("error = %q, want prefix %q", err.Error(), tc.expectedPrefix)
			}
		})
	}
}

func TestMovementValidation_CalculateMovement_ValidBaseRequestSucceeds(t *testing.T) {
	result, err := DefaultEngine().CalculateMovement(b7CreateValidRequest())
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 3 {
		t.Fatalf("len(result.Legs) = %d, want 3", len(result.Legs))
	}
}

func TestMovementValidation_CalculateMovement_AcceptsZeroDistanceOverrideWithZeroDuration(t *testing.T) {
	req := b7CreateValidRequest()
	req.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 0.0, DurationHours: f64Ptr(0.0), Source: "caller"}

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	road := result.Legs[0]
	if road.Length() != 0.0 {
		t.Fatalf("road.Length() = %v, want 0.0", road.Length())
	}
	if road.DurationHours() != 0.0 {
		t.Fatalf("road.DurationHours() = %v, want 0.0", road.DurationHours())
	}
}

func TestMovementValidation_CalculateMovementAsync_RequireNetworkRejectsProviderFailure(t *testing.T) {
	cases := []struct {
		name     string
		status   RoadRouteStatus
		message  string
		expected string
	}{
		{"unavailable_with_detail", RoadRouteUnavailable, "provider detail", "Road leg 1 (GBLGW to GBLHR) could not be routed by stub: provider detail"},
		{"outside_coverage_no_message", RoadRouteOutsideCoverage, "", "Road leg 1 (GBLGW to GBLHR) could not be routed by stub: OutsideCoverage"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := b7CreateProviderRequest(t, &RoadRouteResult{Status: tc.status, Source: "stub", Message: tc.message}, RoadRoutingRequireNetwork)

			_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
			if !errors.Is(err, ErrInvalidOperation) {
				t.Fatalf("expected ErrInvalidOperation, got %v", err)
			}
			if err.Error() != tc.expected {
				t.Fatalf("error = %q, want %q", err.Error(), tc.expected)
			}
		})
	}
}

func TestMovementValidation_CalculateMovementAsync_RejectsUnknownProviderStatus(t *testing.T) {
	req := b7CreateProviderRequest(t, &RoadRouteResult{Status: RoadRouteStatus(99), Source: "stub"}, RoadRoutingPreferNetworkThenEstimate)

	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected ErrInvalidOperation, got %v", err)
	}
	want := "Road-route provider returned unknown status '99'."
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestMovementValidation_CalculateMovementAsync_RejectsNullProviderResult(t *testing.T) {
	req := b7CreateProviderRequest(t, nil, RoadRoutingPreferNetworkThenEstimate)

	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected ErrInvalidOperation, got %v", err)
	}
	want := "Road-route provider returned null for leg 1."
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestMovementValidation_CalculateMovementAsync_RejectsInvalidProviderSuccess(t *testing.T) {
	cases := []struct {
		name           string
		result         *RoadRouteResult
		expectedSuffix string
	}{
		{"nil_distance", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub"}, "invalid distance for leg 1."},
		{"nan_distance", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub", DistanceKm: f64Ptr(math.NaN())}, "invalid distance for leg 1."},
		{"negative_distance", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub", DistanceKm: f64Ptr(-1)}, "invalid distance for leg 1."},
		{"nan_duration", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub", DistanceKm: f64Ptr(50), DurationHours: f64Ptr(math.NaN())}, "invalid duration for leg 1."},
		{"negative_duration", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub", DistanceKm: f64Ptr(50), DurationHours: f64Ptr(-1)}, "invalid duration for leg 1."},
		{"single_point_geometry", &RoadRouteResult{Status: RoadRouteSuccess, Source: "stub", DistanceKm: f64Ptr(50), DurationHours: f64Ptr(1), Geometry: []Coordinate{{-0.19, 51.15}}}, "fewer than two geometry positions for leg 1."},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := b7CreateProviderRequest(t, tc.result, RoadRoutingRequireNetwork)

			_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
			if !errors.Is(err, ErrInvalidOperation) {
				t.Fatalf("expected ErrInvalidOperation, got %v", err)
			}
			if !strings.HasSuffix(err.Error(), tc.expectedSuffix) {
				t.Fatalf("error = %q, want suffix %q", err.Error(), tc.expectedSuffix)
			}
		})
	}
}

func TestMovementValidation_CalculateMovement_RejectsInvalidEstimatorOutput(t *testing.T) {
	cases := []struct {
		name           string
		output         *RoadDistanceEstimate
		expectedPrefix string
		expectedSuffix string
	}{
		{"null", nil, "Road-distance estimator returned null for leg 1.", ""},
		{"blank model", &RoadDistanceEstimate{DistanceKm: 100, Model: " ", Warning: "warning"}, "Road-distance estimator returned a blank model for leg 1.", ""},
		{"blank warning", &RoadDistanceEstimate{DistanceKm: 100, Model: "stub", Warning: ""}, "Road-distance estimator returned a blank warning for leg 1.", ""},
		{"NaN distance", &RoadDistanceEstimate{DistanceKm: math.NaN(), Model: "stub", Warning: "warning"}, "Road-distance estimator 'stub' returned NaN km for a ", " km great-circle lower bound."},
		{"below straight line", &RoadDistanceEstimate{DistanceKm: 1, Model: "stub", Warning: "warning"}, "Road-distance estimator 'stub' returned 1 km for a ", " km great-circle lower bound."},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
			if err != nil {
				t.Fatalf("ParseMovement failed: %v", err)
			}
			req := NewMovementRequest(legs...)
			req.RoadDistanceEstimator = &b7StubEstimator{est: tc.output}

			_, err = DefaultEngine().CalculateMovement(req)
			if !errors.Is(err, ErrInvalidOperation) {
				t.Fatalf("expected ErrInvalidOperation, got %v", err)
			}
			if tc.expectedSuffix == "" {
				if err.Error() != tc.expectedPrefix {
					t.Fatalf("error = %q, want %q", err.Error(), tc.expectedPrefix)
				}
			} else {
				if !strings.HasPrefix(err.Error(), tc.expectedPrefix) || !strings.HasSuffix(err.Error(), tc.expectedSuffix) {
					t.Fatalf("error = %q, want prefix %q and suffix %q", err.Error(), tc.expectedPrefix, tc.expectedSuffix)
				}
			}
		})
	}
}

func TestMovementValidation_CalculateMovementAsync_ProviderFallbackWarningPrefixesEstimatorWarning(t *testing.T) {
	req := b7CreateProviderRequest(t, &RoadRouteResult{Status: RoadRouteUnavailable, Source: "stub"}, RoadRoutingPreferNetworkThenEstimate)
	req.RoadDistanceEstimator = &b7StubEstimator{
		est: &RoadDistanceEstimate{DistanceKm: 100, Model: "stub-model", Warning: "Stub warning."},
	}

	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatalf("CalculateMovementContext failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("len(res.Legs) = %d, want 1", len(res.Legs))
	}
	road := res.Legs[0]
	wantWarning := "stub returned Unavailable: no reason supplied. Stub warning."
	if road.Feature.Properties.DistanceWarning == nil || *road.Feature.Properties.DistanceWarning != wantWarning {
		t.Fatalf("DistanceWarning = %v, want %q", road.Feature.Properties.DistanceWarning, wantWarning)
	}
	if road.Feature.Properties.DistanceSource == nil || *road.Feature.Properties.DistanceSource != "stub-model" {
		t.Fatalf("DistanceSource = %v, want stub-model", road.Feature.Properties.DistanceSource)
	}
}

func TestMovementValidation_CalculateMovement_RejectsLocationWithoutFunctionForMode(t *testing.T) {
	cases := []struct {
		legs           string
		expectedPrefix string
	}{
		{"GBLHR to GBFXT Sea", "Leg 1 uses Sea, but its from location GBLHR is recorded as airport rather than a compatible sea terminal. If the UN/LOCODE record is incomplete"},
		{"GBFXT to GBLHR Air", "Leg 1 uses Air, but its from location GBFXT is recorded as sea port rather than a compatible air terminal. If the UN/LOCODE record is incomplete"},
		{"GBFXT to DEDUI Rail", "Leg 1 uses Rail, but its from location GBFXT is recorded as sea port rather than a compatible rail terminal. If the UN/LOCODE record is incomplete"},
		{"DEDUI to GBLHR Rail", "Leg 1 uses Rail, but its to location GBLHR is recorded as airport rather than a compatible rail terminal. If the UN/LOCODE record is incomplete"},
	}

	for _, tc := range cases {
		t.Run(tc.legs, func(t *testing.T) {
			_, err := CalculateMovementText(tc.legs, nil, nil, nil, nil, nil)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), tc.expectedPrefix) {
				t.Fatalf("error = %q, want prefix %q", err.Error(), tc.expectedPrefix)
			}
		})
	}
}

func TestMovementValidation_CalculateMovement_RejectsWaypointKindTheLocationDoesNotServe(t *testing.T) {
	cases := []struct {
		legs        string
		wantContain string
		wantPrefix  string
	}{
		{"Station GBFXT to Station DEDUI Rail", "GBFXT is declared as Station, but UN/LOCODE records sea port. If the UN/LOCODE record is incomplete", ""},
		{"Terminal GBLHR to Terminal DEDUI Road", "GBLHR is declared as Terminal, but UN/LOCODE records airport. If the UN/LOCODE record is incomplete", ""},
		{"Depot GBLGW to Depot DEDUI Road", "GBLGW is declared as Depot, but UN/LOCODE records airport. If the UN/LOCODE record is incomplete", ""},
		{"Depot DEDUI to Depot GBFXT Road", "", "Leg 1 to location GBFXT is declared as Depot, but UN/LOCODE records sea port. If the UN/LOCODE record is incomplete"},
	}

	for _, tc := range cases {
		t.Run(tc.legs, func(t *testing.T) {
			_, err := CalculateMovementText(tc.legs, nil, nil, nil, nil, nil)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
			if tc.wantPrefix != "" && !strings.HasPrefix(err.Error(), tc.wantPrefix) {
				t.Fatalf("error = %q, want prefix %q", err.Error(), tc.wantPrefix)
			}
			if tc.wantContain != "" && !strings.Contains(err.Error(), tc.wantContain) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantContain)
			}
		})
	}
}

func TestMovementValidation_CalculateMovement_AcceptsWaypointKindTheLocationServes(t *testing.T) {
	cases := []string{
		"Station DEHAM to Station DEDUI Rail",
		"Terminal GBFXT to Terminal DEDUI Road",
		"Depot DEHAM to Depot DEDUI Road",
		"Terminal NLRTM to Depot DEDUI Rail",
	}

	for _, legs := range cases {
		t.Run(legs, func(t *testing.T) {
			result, err := CalculateMovementText(legs, nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText(%q) failed: %v", legs, err)
			}
			if len(result.Legs) != 1 || result.Legs[0].Length() <= 0.0 {
				t.Fatalf("expected 1 leg with positive length, got len=%d length=%v", len(result.Legs), result.Legs[0].Length())
			}
		})
	}
}

func TestMovementValidation_CalculateMovement_TypedPlanWaypointsAreValidatedLikeParsedKinds(t *testing.T) {
	accepted := PlanFrom(StationWaypoint("DEHAM")).
		ThenTo(DepotWaypoint("DEDUI"), ModeRail).
		ThenTo(TerminalWaypoint("NLRTM"), ModeRoad)
	rejected := PlanFrom(StationWaypoint("GBFXT")).
		ThenTo(StationWaypoint("DEDUI"), ModeRail)

	res, err := CalculateMovementPlan(accepted, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("accepted plan failed: %v", err)
	}
	if len(res.Legs) != 2 {
		t.Fatalf("len(res.Legs) = %d, want 2", len(res.Legs))
	}

	_, err = CalculateMovementPlan(rejected, nil, nil, nil, nil, nil)
	assertErrIs(t, err, ErrInvalidArgument, "GBFXT is declared as Station")
}

func TestMovementValidation_CalculateMovement_CoordinateOnlyLocationsHaveNoFunctionToCheck(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{
			From: LocationFromCoordinate(b7ValInland, ""),
			To:   LocationFromCoordinate(b7ValWarehouse, ""),
			Mode: ModeRail,
		},
	)

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("len(res.Legs) = %d, want 1", len(res.Legs))
	}
}
