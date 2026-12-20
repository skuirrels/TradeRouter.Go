package traderouter

import (
	"errors"
	"strings"
	"testing"
)

func TestRailValidation_AcceptsMultimodalFacility(t *testing.T) {
	cases := []string{
		"INTMX to INTKD Rail",
		"Depot INTMX to Station INTKD Rail",
	}

	for _, legs := range cases {
		t.Run(legs, func(t *testing.T) {
			result, err := CalculateMovementText(legs, nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText(%q) failed: %v", legs, err)
			}
			if len(result.Legs) != 1 {
				t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
			}
			if result.Legs[0].Length() <= 0.0 {
				t.Fatalf("leg.Length() = %v, want > 0.0", result.Legs[0].Length())
			}
		})
	}
}

func TestRailValidation_RejectionNamesAdditionalLocationFunctions(t *testing.T) {
	_, err := CalculateMovementText("GBFXT to DEDUI Rail", nil, nil, nil, nil, nil)
	if err == nil {
		t.Fatalf("expected ErrInvalidArgument, got nil")
	}
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	const want = "Leg 1 uses Rail, but its from location GBFXT is recorded as sea port rather than a compatible rail terminal. " +
		"If the UN/LOCODE record is incomplete, declare the function in MovementRequest.AdditionalLocationFunctions."
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestRailValidation_AdditionalLocationFunctionsAcceptDeclaredRailTerminal(t *testing.T) {
	// Maslianico is recorded only as a road terminal; the caller's own sources are assumed to show a rail siding.
	plan := PlanFrom(StationWaypoint("ITMLN")).
		ThenTo(StationWaypoint("DEDUI"), ModeRail)
	request := NewMovementRequest(plan.Legs()...)

	_, err := DefaultEngine().CalculateMovement(request)
	if err == nil {
		t.Fatalf("expected ErrInvalidArgument before declaring rail function, got nil")
	}
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	if !strings.Contains(err.Error(), "ITMLN is declared as Station, but UN/LOCODE records road terminal.") ||
		!strings.HasSuffix(err.Error(), "AdditionalLocationFunctions.") {
		t.Fatalf("unexpected error message: %q", err.Error())
	}

	request.AdditionalLocationFunctions["itmln"] = FuncRailTerminal
	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement with AdditionalLocationFunctions failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.From, "ITMLN", "From")
	if leg.Length() <= 500.0 {
		t.Fatalf("leg.Length() = %v, want > 500.0", leg.Length())
	}
}

func TestRailValidation_AdditionalLocationFunctionsDoNotAffectOtherCodes(t *testing.T) {
	legs, err := ParseMovement("GBFXT to DEDUI Rail")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.AdditionalLocationFunctions["ITMLN"] = FuncRailTerminal

	_, err = DefaultEngine().CalculateMovement(request)
	if err == nil {
		t.Fatalf("expected ErrInvalidArgument, got nil")
	}
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	const wantPrefix = "Leg 1 uses Rail, but its from location GBFXT"
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestRailValidation_RejectsInvalidRequest(t *testing.T) {
	cases := []struct {
		name           string
		expectedPrefix string
		mutate         func(*MovementRequest)
	}{
		{
			name:           "rail override on road leg",
			expectedPrefix: "Rail route override sequence 1 does not refer to a rail leg.",
			mutate:         func(r *MovementRequest) { r.RailRouteOverrides[1] = &SuppliedRoute{DistanceKm: 10} },
		},
		{
			name:           "rail override past end",
			expectedPrefix: "Rail route override sequence 3 is outside the movement's leg range.",
			mutate:         func(r *MovementRequest) { r.RailRouteOverrides[3] = &SuppliedRoute{DistanceKm: 10} },
		},
		{
			name:           "rail override negative distance",
			expectedPrefix: "Rail route override sequence 2 has an invalid distance.",
			mutate:         func(r *MovementRequest) { r.RailRouteOverrides[2] = &SuppliedRoute{DistanceKm: -1} },
		},
		{
			name:           "road override on rail leg",
			expectedPrefix: "Road route override sequence 2 does not refer to a road leg.",
			mutate:         func(r *MovementRequest) { r.RoadRouteOverrides[2] = &SuppliedRoute{DistanceKm: 10} },
		},
		{
			name:           "blank additional function key",
			expectedPrefix: "Additional location function keys cannot be blank.",
			mutate:         func(r *MovementRequest) { r.AdditionalLocationFunctions[" "] = FuncRailTerminal },
		},
		{
			name:           "unknown additional function flag",
			expectedPrefix: "Additional location functions for ITMLN contain unknown flags.",
			mutate:         func(r *MovementRequest) { r.AdditionalLocationFunctions["ITMLN"] = LocationFunctions(256) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legs, err := ParseMovement("Pickup GBLGW to GBFXT Road\nDEHAM to DEDUI Rail")
			if err != nil {
				t.Fatalf("ParseMovement failed: %v", err)
			}
			request := NewMovementRequest(legs...)
			tc.mutate(request)

			_, err = DefaultEngine().CalculateMovement(request)
			if err == nil {
				t.Fatalf("expected ErrInvalidArgument, got nil")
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
