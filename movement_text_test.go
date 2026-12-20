package traderouter

import (
	"context"
	"strings"
	"testing"
)

// The report for a movement with no fallback, as it was before fallback warnings were added. The road legs are
// circuity estimates, so they carry the estimator's distance_warning, which the report does not print.
var b7NoFallbackTable = []string{
	"Leg Kind      Mode  From   To      Distance       Distance basis   Modelled transit time       CO2e rate  CO2e per tonne  CO2e total               Basis  Choke points",
	"                                                                                   hours      g per t-km  kg per t cargo          kg",
	"1   Pickup    Road  GBLGW  GBFXT        183 km   circuity_estimate                     3.0           125.0            22.9         457  teu_average_weight  ",
	"2   Main      Sea   GBFXT  SGSIN     15,402 km    maritime_network                   895.2             7.3           113.0       2,261                 teu  Gibraltar, Suez, Bab-el-Mandeb, Malacca",
	"3   Main      Sea   SGSIN  AUMEL      7,300 km    maritime_network                   391.6             7.3            53.6       1,072                 teu  Sunda",
	"4   Delivery  Road  AUMEL  AUMRS      1,011 km   circuity_estimate                    16.8           125.0           126.4       2,527  teu_average_weight  ",
	"Total                                23,896 km                                     1,306.7                           315.9       6,317                      for 12 t of cargo in 2 TEU",
	"Modelled minimum = 786.0 h travel + 376.7 h sea operations + 96 h port handling + 48 h connections = 1,306.7 h (54.4 days)",
}

var b7NoFallbackNotes = []string{
	"Distance basis = maritime_network/road_network are network routes; circuity_estimate is a planning estimate; great_circle is straight-line",
	"Timing         = planning lower bound from configured assumptions; excludes carrier schedules, customs and disruption",
	"CO2e rate      = grams of CO2e emitted moving 1 tonne 1 km (configured factor for the mode)",
	"CO2e per tonne = rate × leg distance: kg of CO2e for each tonne of cargo carried over the leg",
	"CO2e total     = kg of CO2e for this shipment: 73.4 g per TEU-km on sea legs, the greater of cargo weight and 10 t per TEU on road and rail legs, cargo weight on air legs",
}

const b7GoogleForbidden = "Google Routes returned HTTP 403 PERMISSION_DENIED: The caller does not have permission"

type b7StubEstimator struct {
	est *RoadDistanceEstimate
}

func (s *b7StubEstimator) Estimate(_ *RoadDistanceEstimateRequest) (*RoadDistanceEstimate, error) {
	return s.est, nil
}

func b7CalculateNoFallbackMovement(t *testing.T) *MovementResult {
	t.Helper()
	plan := PlanFrom(PlaceWaypoint("GBLGW")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea).
		DeliverTo(PlaceWaypoint("AUMRS"), ModeRoad)
	opts := NewOptions()
	opts.ReturnPassages = true
	res, err := CalculateMovementPlan(plan, nil, opts, nil, f64Ptr(12.0), f64Ptr(2.0))
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	return res
}

func TestMovementText_ToText_ReportsTheCompleteMovementWithoutCallerFormatting(t *testing.T) {
	plan := PlanFrom(PlaceWaypoint("GBLGW")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea).
		DeliverTo(PlaceWaypoint("AUMRS"), ModeRoad)
	opts := NewOptions()
	opts.ReturnPassages = true
	result, err := CalculateMovementPlan(plan, nil, opts, nil, f64Ptr(12.0), f64Ptr(2.0))
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}

	text := result.ToText(true)

	if !strings.HasPrefix(text, "Leg Kind") {
		t.Fatalf("expected text to start with 'Leg Kind', got %q", text[:min(40, len(text))])
	}
	mustContain := []string{
		"Modelled transit time",
		"Distance basis",
		"Pickup    Road  GBLGW  GBFXT",
		"Main      Sea   GBFXT  SGSIN",
		"Delivery  Road  AUMEL  AUMRS",
		"Gibraltar, Suez, Bab-el-Mandeb, Malacca",
		"Sunda",
		"Modelled minimum =",
		"sea operations",
		"port handling",
		"connections",
		"planning lower bound",
		"circuity_estimate is a planning estimate",
		formatNumberCommas(result.TotalLength, 0),
		formatNumberCommas(result.TotalTransitHours, 1),
		formatNumberCommas(*result.TotalCo2eKg, 0),
		"for 12 t of cargo in 2 TEU",
		"73.4 g per TEU-km on sea legs",
		"  teu_average_weight",
		"the greater of cargo weight and 10 t per TEU on road and rail legs",
	}
	for _, want := range mustContain {
		if !strings.Contains(text, want) {
			t.Errorf("expected text to contain %q\nfull text:\n%s", want, text)
		}
	}
	if strings.Contains(text, "supplied is") {
		t.Errorf("expected text NOT to contain 'supplied is'")
	}
}

func TestMovementText_ToText_CanOmitColumnExplanations(t *testing.T) {
	result, err := CalculateMovementText("Port GBFXT to Port SGSIN Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	text := result.ToText(false)

	if !strings.Contains(text, "GBFXT  SGSIN") {
		t.Errorf("expected text to contain 'GBFXT  SGSIN'")
	}
	if !strings.Contains(text, "Modelled minimum =") {
		t.Errorf("expected text to contain 'Modelled minimum ='")
	}
	if strings.Contains(text, "grams of CO2e emitted") {
		t.Errorf("expected text NOT to contain 'grams of CO2e emitted'")
	}
}

func TestMovementText_ToText_WithoutFallback_IsUnchanged(t *testing.T) {
	result := b7CalculateNoFallbackMovement(t)

	hasWarning := false
	for _, leg := range result.Legs {
		if leg.Feature.Properties.DistanceWarning != nil {
			hasWarning = true
			break
		}
	}
	if !hasWarning {
		t.Fatalf("ordinary estimates carry the estimator's caveat, which the report leaves to the distance basis footnote")
	}

	allLines := make([]string, 0, len(b7NoFallbackTable)+len(b7NoFallbackNotes))
	allLines = append(allLines, b7NoFallbackTable...)
	allLines = append(allLines, b7NoFallbackNotes...)
	wantFull := strings.TrimRight(strings.Join(allLines, "\n"), " \t\r\n")
	wantNoNotes := strings.TrimRight(strings.Join(b7NoFallbackTable, "\n"), " \t\r\n")

	if got := strings.ReplaceAll(result.ToText(true), "\r\n", "\n"); got != wantFull {
		t.Fatalf("ToText(true) mismatch:\nGOT:\n%s\n\nWANT:\n%s", got, wantFull)
	}
	if got := strings.ReplaceAll(result.ToText(false), "\r\n", "\n"); got != wantNoNotes {
		t.Fatalf("ToText(false) mismatch:\nGOT:\n%s\n\nWANT:\n%s", got, wantNoNotes)
	}
}

func TestMovementText_ToText_PrintsRoadProviderFallbackWarning(t *testing.T) {
	cases := []struct {
		name     string
		status   RoadRouteStatus
		message  string
		expected string
	}{
		{
			name:     "forbidden",
			status:   RoadRouteUnavailable,
			message:  b7GoogleForbidden,
			expected: "Leg 1 warning  = google-routes returned Unavailable: Google Routes returned HTTP 403 PERMISSION_DENIED: The caller does not have permission. Estimated with a distance-decay circuity model because no road-network route was available.",
		},
		{
			name:     "trailing_period_and_space",
			status:   RoadRouteUnavailable,
			message:  "The OSRM request timed out. ",
			expected: "Leg 1 warning  = google-routes returned Unavailable: The OSRM request timed out. Estimated with a distance-decay circuity model because no road-network route was available.",
		},
		{
			name:     "blank_message",
			status:   RoadRouteUnavailable,
			message:  "  ",
			expected: "Leg 1 warning  = google-routes returned Unavailable: no reason supplied. Estimated with a distance-decay circuity model because no road-network route was available.",
		},
		{
			name:     "multiline_outside_coverage",
			status:   RoadRouteOutsideCoverage,
			message:  "no coverage\u2028for\r\nthis area",
			expected: "Leg 1 warning  = google-routes returned OutsideCoverage: no coverage for this area. Estimated with a distance-decay circuity model because no road-network route was available.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legs, err := ParseMovement("Pickup GBLGW to Port GBFXT Road\nPort GBFXT to Port NLRTM Sea")
			if err != nil {
				t.Fatalf("ParseMovement failed: %v", err)
			}
			req := NewMovementRequest(legs...)
			req.RoadRouteProvider = &funcRoadProvider{
				fn: func(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
					return &RoadRouteResult{
						Status:  tc.status,
						Source:  "google-routes",
						Message: tc.message,
					}, nil
				},
			}
			req.RoadRoutingMode = RoadRoutingPreferNetworkThenEstimate

			result, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
			if err != nil {
				t.Fatalf("CalculateMovementContext failed: %v", err)
			}

			if result.Legs[0].Feature.Properties.DistanceBasis == nil || *result.Legs[0].Feature.Properties.DistanceBasis != "circuity_estimate" {
				t.Fatalf("DistanceBasis = %v, want circuity_estimate", result.Legs[0].Feature.Properties.DistanceBasis)
			}

			for _, includeExplanations := range []bool{true, false} {
				lines := strings.Split(strings.ReplaceAll(result.ToText(includeExplanations), "\r\n", "\n"), "\n")
				summary := -1
				for i, line := range lines {
					if strings.HasPrefix(line, "Modelled minimum = ") {
						summary = i
						break
					}
				}
				if summary < 0 {
					t.Fatalf("Modelled minimum line not found")
				}
				if summary+1 >= len(lines) || lines[summary+1] != tc.expected {
					t.Fatalf("includeExplanations=%v: line after summary = %q, want %q", includeExplanations, lines[summary+1], tc.expected)
				}
				warningLines := 0
				for _, line := range lines {
					if strings.Contains(line, "warning") {
						warningLines++
					}
				}
				if warningLines != 1 {
					t.Fatalf("includeExplanations=%v: expected single warning line, got %d", includeExplanations, warningLines)
				}
				if includeExplanations {
					if summary+2 >= len(lines) || !strings.HasPrefix(lines[summary+2], "Distance basis = ") {
						t.Fatalf("expected Distance basis line after warning, got %v", lines[summary+2])
					}
				} else {
					if len(lines) != summary+2 {
						t.Fatalf("expected %d lines without explanations, got %d", summary+2, len(lines))
					}
				}
			}

			rawJSON, err := result.ToJSON(false)
			if err != nil {
				t.Fatalf("ToJSON failed: %v", err)
			}
			if strings.Contains(strings.ToLower(rawJSON), "fallback") {
				t.Fatalf("the GeoJSON shape is unchanged: should not contain 'fallback'")
			}
		})
	}
}

func TestMovementText_ToText_EstimateOnlyWithAProvider_PrintsNoWarning(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.RoadRouteProvider = &funcRoadProvider{
		fn: func(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
			return &RoadRouteResult{Status: RoadRouteUnavailable, Source: "google-routes"}, nil
		},
	}
	req.RoadRoutingMode = RoadRoutingEstimateOnly

	result, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatalf("CalculateMovementContext failed: %v", err)
	}

	if result.Legs[0].Feature.Properties.DistanceWarning == nil {
		t.Fatalf("the estimate still carries its caveat")
	}
	if strings.Contains(result.ToText(true), "warning") {
		t.Fatalf("expected ToText not to contain 'warning'")
	}
}

func TestMovementText_ToText_TrimsTrailingWhitespaceFromAWarning(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.RoadRouteProvider = &funcRoadProvider{
		fn: func(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
			return &RoadRouteResult{Status: RoadRouteUnavailable, Source: "stub", Message: "down"}, nil
		},
	}
	req.RoadRoutingMode = RoadRoutingPreferNetworkThenEstimate
	req.RoadDistanceEstimator = &b7StubEstimator{
		est: &RoadDistanceEstimate{DistanceKm: 200, Model: "stub-model", Warning: "Stub warning.\n"},
	}

	result, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatalf("CalculateMovementContext failed: %v", err)
	}

	lines := strings.Split(strings.ReplaceAll(result.ToText(true), "\r\n", "\n"), "\n")
	want := "Leg 1 warning  = stub returned Unavailable: down. Stub warning."
	found := false
	for _, line := range lines {
		if line == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected lines to contain %q, got:\n%s", want, strings.Join(lines, "\n"))
	}
}

func TestMovementText_ToText_PrintsRailFallbackWarning(t *testing.T) {
	result, err := CalculateMovementText("DEDUI to PLWAW Rail", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	lines := strings.Split(strings.ReplaceAll(result.ToText(true), "\r\n", "\n"), "\n")
	want := "Leg 1 warning  = DEDUI to PLWAW is outside the United States, Canada and Mexico, the only countries the embedded rail network covers. " +
		"Great-circle distance used: a straight-line lower bound, shorter than the shortest feasible rail distance that ISO 14083 and GLEC call for. " +
		"Supply the distance in MovementRequest.RailRouteOverrides where it is known."
	found := false
	for _, line := range lines {
		if line == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected lines to contain %q, got:\n%s", want, strings.Join(lines, "\n"))
	}
}

func TestMovementText_ToText_PadsTheLabelLikeTheFootnotesAndNumbersEachLeg(t *testing.T) {
	result, err := CalculateMovementText("DEDUS to DEDUI Road\nDEDUI to PLWAW Rail", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	lines := strings.Split(strings.ReplaceAll(result.ToText(false), "\r\n", "\n"), "\n")
	last := lines[len(lines)-1]
	wantPrefix := "Leg 2 warning  = DEDUI to PLWAW is outside the United States, Canada and Mexico"
	if !strings.HasPrefix(last, wantPrefix) {
		t.Fatalf("last line = %q, want prefix %q", last, wantPrefix)
	}
}
