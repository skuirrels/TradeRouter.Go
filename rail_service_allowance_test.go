package traderouter

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func b5RailAllowanceRequest(t *testing.T, from, to string) *MovementRequest {
	t.Helper()
	legs, err := ParseMovement(fmt.Sprintf("Station %s to Station %s Rail", from, to))
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	return NewMovementRequest(legs...)
}

func TestRailServiceAllowance_Defaults_KeepRailTransitTimeAsDistanceDividedBySpeed(t *testing.T) {
	result, err := DefaultEngine().CalculateMovement(b5RailAllowanceRequest(t, "CAMTR", "USDET"))
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	almostEqual(t, leg.DurationHours(), leg.Length()/80.0, 1e-6, "DurationHours")
	if leg.RailTerminalHours() != 0.0 {
		t.Fatalf("RailTerminalHours = %v, want 0.0", leg.RailTerminalHours())
	}
	if leg.RailInterchangeHours() != 0.0 {
		t.Fatalf("RailInterchangeHours = %v, want 0.0", leg.RailInterchangeHours())
	}
	if leg.BorderHours() != 0.0 {
		t.Fatalf("BorderHours = %v, want 0.0", leg.BorderHours())
	}
	if leg.TransitHours() != leg.DurationHours() {
		t.Fatalf("TransitHours = %v, want DurationHours = %v", leg.TransitHours(), leg.DurationHours())
	}
	if leg.Feature.Properties.BorderCrossings == nil || *leg.Feature.Properties.BorderCrossings != 1 {
		t.Fatalf("BorderCrossings = %v, want 1 (the counts are reported even when no hours are charged)", leg.Feature.Properties.BorderCrossings)
	}
}

func TestRailServiceAllowance_TerminalDwell_IsAddedForBothEndsOfEveryRailLeg(t *testing.T) {
	request := b5RailAllowanceRequest(t, "CAMTR", "USDET")
	request.RailOriginTerminalHours = 24.0
	request.RailDestinationTerminalHours = 12.0

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	if leg.RailTerminalHours() != 36.0 {
		t.Fatalf("leg.RailTerminalHours() = %v, want 36.0", leg.RailTerminalHours())
	}
	almostEqual(t, leg.TransitHours(), leg.DurationHours()+36.0, 1e-9, "leg.TransitHours()")
	if result.TotalRailTerminalHours != 36.0 {
		t.Fatalf("TotalRailTerminalHours = %v, want 36.0", result.TotalRailTerminalHours)
	}
	almostEqual(t, result.TotalTransitHours, result.TotalDurationHours+36.0, 1e-9, "result.TotalTransitHours")
}

func TestRailServiceAllowance_BorderCrossing_IsChargedOnACanadaToUnitedStatesLeg(t *testing.T) {
	request := b5RailAllowanceRequest(t, "CAMTR", "USDET")
	request.RailBorderCrossingHours = 6.0

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	if leg.Feature.Properties.BorderCrossings == nil || *leg.Feature.Properties.BorderCrossings != 1 {
		t.Fatalf("BorderCrossings = %v, want 1", leg.Feature.Properties.BorderCrossings)
	}
	if leg.BorderHours() != 6.0 {
		t.Fatalf("BorderHours = %v, want 6.0", leg.BorderHours())
	}
	almostEqual(t, leg.TransitHours(), leg.DurationHours()+6.0, 1e-9, "TransitHours")
}

func TestRailServiceAllowance_BorderCrossing_IsNotChargedWithinOneCountry(t *testing.T) {
	request := b5RailAllowanceRequest(t, "USLAX", "USCHI")
	request.RailBorderCrossingHours = 6.0

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	if leg.Feature.Properties.BorderCrossings == nil || *leg.Feature.Properties.BorderCrossings != 0 {
		t.Fatalf("BorderCrossings = %v, want 0", leg.Feature.Properties.BorderCrossings)
	}
	if leg.BorderHours() != 0.0 {
		t.Fatalf("BorderHours = %v, want 0.0", leg.BorderHours())
	}
}

func TestRailServiceAllowance_CountBorderCrossings_FollowsTheEndCountries(t *testing.T) {
	cases := []struct {
		from     string
		to       string
		expected int
	}{
		{"US", "CA", 1},
		{"CA", "US", 1},
		{"MX", "US", 1},
		{"CA", "MX", 2},
		{"US", "US", 0},
		{"GB", "US", 0},
		{"", "US", 0},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_to_%s", tc.from, tc.to), func(t *testing.T) {
			if got := CountBorderCrossings(tc.from, tc.to); got != tc.expected {
				t.Fatalf("CountBorderCrossings(%q, %q) = %d, want %d", tc.from, tc.to, got, tc.expected)
			}
		})
	}
}

func TestRailServiceAllowance_CountClassIInterchanges_CountsOnlyClassIRailroadsWithALongStretchOfTheRoute(t *testing.T) {
	segments := []RailSegment{
		{Owner: "BNSF", Km: 1400.0},
		{Owner: "UP", Km: 600.0}, // parallel line the shortest path borrows: not counted
		{Owner: "BNSF", Km: 900.0},
		{Owner: "NIRC", Km: 70.0}, // commuter track, not Class I
		{Owner: "", Km: 5.0},
		{Owner: "NS", Km: 1200.0},
	}

	if got := CountClassIInterchanges(segments); got != 1 {
		t.Fatalf("CountClassIInterchanges(segments) = %d, want 1", got)
	}
	if got := CountClassIInterchanges([]RailSegment{
		{Owner: "UP", Km: 500.0},
		{Owner: "BNSF", Km: 500.0},
	}); got != 0 {
		t.Fatalf("CountClassIInterchanges(short segments) = %d, want 0", got)
	}
	if got := CountClassIInterchanges([]RailSegment{}); got != 0 {
		t.Fatalf("CountClassIInterchanges(empty) = %d, want 0", got)
	}
}

func TestRailServiceAllowance_Interchanges_AreEstimatedFromTheRoutedPath(t *testing.T) {
	cases := []struct {
		from     string
		to       string
		expected int
	}{
		{"USLAX", "USCHI", 0}, // BNSF or UP single-line, though the path weaves between their lines
		{"CAMTR", "USDET", 0}, // CN single-line
		{"USLAX", "USNYC", 1}, // western railroad to eastern railroad
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_to_%s", tc.from, tc.to), func(t *testing.T) {
			request := b5RailAllowanceRequest(t, tc.from, tc.to)
			request.RailInterchangeHours = 24.0

			result, err := DefaultEngine().CalculateMovement(request)
			if err != nil {
				t.Fatalf("CalculateMovement failed: %v", err)
			}
			if len(result.Legs) != 1 {
				t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
			}
			leg := result.Legs[0]

			if leg.Feature.Properties.RailInterchanges == nil || *leg.Feature.Properties.RailInterchanges != tc.expected {
				t.Fatalf("RailInterchanges = %v, want %d", leg.Feature.Properties.RailInterchanges, tc.expected)
			}
			wantHours := 24.0 * float64(tc.expected)
			if leg.RailInterchangeHours() != wantHours {
				t.Fatalf("RailInterchangeHours = %v, want %v", leg.RailInterchangeHours(), wantHours)
			}
			almostEqual(t, leg.TransitHours(), leg.DurationHours()+wantHours, 1e-9, "TransitHours")
		})
	}
}

func TestRailServiceAllowance_InterchangeCounts_OverrideTheEstimateAndApplyToGreatCircleLegs(t *testing.T) {
	request := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(Coordinate{Longitude: -0.1278, Latitude: 51.5074}, "London"),
		To:   LocationFromCoordinate(Coordinate{Longitude: 1.3108, Latitude: 51.9630}, "Felixstowe"),
		Mode: ModeRail,
		Kind: LegMain,
	})
	request.RailInterchangeHours = 10.0
	request.RailInterchangeCounts[1] = 2

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "great_circle", "DistanceBasis")
	if leg.Feature.Properties.RailInterchanges == nil || *leg.Feature.Properties.RailInterchanges != 2 {
		t.Fatalf("RailInterchanges = %v, want 2", leg.Feature.Properties.RailInterchanges)
	}
	if leg.RailInterchangeHours() != 20.0 {
		t.Fatalf("RailInterchangeHours = %v, want 20.0", leg.RailInterchangeHours())
	}
	if leg.Feature.Properties.BorderCrossings == nil || *leg.Feature.Properties.BorderCrossings != 0 {
		t.Fatalf("BorderCrossings = %v, want 0 (coordinate-only ends have no country)", leg.Feature.Properties.BorderCrossings)
	}
}

func TestRailServiceAllowance_Allowances_AreReportedInTheJsonAndOnlyOnRailLegs(t *testing.T) {
	legs, err := ParseMovement("Port MAPTM to Port CAMTR Sea\nStation CAMTR to Station USDET Rail")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.RailOriginTerminalHours = 24.0
	request.RailDestinationTerminalHours = 24.0
	request.RailBorderCrossingHours = 12.0

	result, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	features := doc["features"].([]any)
	sea := features[0].(map[string]any)["properties"].(map[string]any)
	if _, ok := sea["rail_terminal_hours"]; ok {
		t.Fatalf("sea leg unexpectedly contains rail_terminal_hours")
	}
	if _, ok := sea["border_hours"]; ok {
		t.Fatalf("sea leg unexpectedly contains border_hours")
	}

	rail := features[1].(map[string]any)["properties"].(map[string]any)
	if got := rail["rail_terminal_hours"].(float64); got != 48.0 {
		t.Fatalf("rail rail_terminal_hours = %v, want 48.0", got)
	}
	if got := int(rail["rail_interchanges"].(float64)); got != 0 {
		t.Fatalf("rail rail_interchanges = %d, want 0", got)
	}
	if got := int(rail["border_crossings"].(float64)); got != 1 {
		t.Fatalf("rail border_crossings = %d, want 1", got)
	}
	if got := rail["border_hours"].(float64); got != 12.0 {
		t.Fatalf("rail border_hours = %v, want 12.0", got)
	}

	totals := doc["properties"].(map[string]any)
	if got := totals["total_rail_terminal_hours"].(float64); got != 48.0 {
		t.Fatalf("total_rail_terminal_hours = %v, want 48.0", got)
	}
	if got := totals["total_rail_interchange_hours"].(float64); got != 0.0 {
		t.Fatalf("total_rail_interchange_hours = %v, want 0.0", got)
	}
	if got := totals["total_border_hours"].(float64); got != 12.0 {
		t.Fatalf("total_border_hours = %v, want 12.0", got)
	}

	if result.Legs[0].RailTerminalHours() != 0.0 {
		t.Fatalf("sea leg RailTerminalHours = %v, want 0.0", result.Legs[0].RailTerminalHours())
	}
	almostEqual(t, result.TotalTransitHours,
		result.Legs[0].TransitHours()+result.Legs[1].DurationHours()+48.0+12.0,
		1e-9, "TotalTransitHours")
}

func TestRailServiceAllowance_TextSummary_NamesRailAllowancesOnlyWhenSet(t *testing.T) {
	plain, err := DefaultEngine().CalculateMovement(b5RailAllowanceRequest(t, "CAMTR", "USDET"))
	if err != nil {
		t.Fatalf("CalculateMovement(plain) failed: %v", err)
	}
	request := b5RailAllowanceRequest(t, "CAMTR", "USDET")
	request.RailOriginTerminalHours = 24.0
	withDwell, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement(withDwell) failed: %v", err)
	}

	if plainText := plain.ToText(false); strings.Contains(plainText, "rail terminals") {
		t.Fatalf("plain summary should not contain 'rail terminals':\n%s", plainText)
	}
	if dwellText := withDwell.ToText(false); !strings.Contains(dwellText, "+ 24 h rail terminals") {
		t.Fatalf("withDwell summary should contain '+ 24 h rail terminals':\n%s", dwellText)
	}
}

func TestRailServiceAllowance_InvalidAllowanceHours_AreRejected(t *testing.T) {
	cases := []struct {
		property string
		value    float64
		apply    func(*MovementRequest, float64)
	}{
		{"RailOriginTerminalHours", -1.0, func(r *MovementRequest, v float64) { r.RailOriginTerminalHours = v }},
		{"RailDestinationTerminalHours", math.NaN(), func(r *MovementRequest, v float64) { r.RailDestinationTerminalHours = v }},
		{"RailInterchangeHours", math.Inf(1), func(r *MovementRequest, v float64) { r.RailInterchangeHours = v }},
		{"RailBorderCrossingHours", -0.5, func(r *MovementRequest, v float64) { r.RailBorderCrossingHours = v }},
	}

	for _, tc := range cases {
		t.Run(tc.property, func(t *testing.T) {
			request := b5RailAllowanceRequest(t, "CAMTR", "USDET")
			tc.apply(request, tc.value)

			_, err := DefaultEngine().CalculateMovement(request)
			b5AssertOutOfRangeParam(t, err, tc.property)
		})
	}
}

func TestRailServiceAllowance_InterchangeCount_ForANonRailLegIsRejected(t *testing.T) {
	legs, err := ParseMovement("Port MAPTM to Port CAMTR Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.RailInterchangeCounts[1] = 0

	_, err = DefaultEngine().CalculateMovement(request)
	assertErrIs(t, err, ErrInvalidArgument, "does not refer to a rail leg")
}

func TestRailServiceAllowance_InterchangeCount_MustNotBeNegative(t *testing.T) {
	request := b5RailAllowanceRequest(t, "CAMTR", "USDET")
	request.RailInterchangeCounts[1] = -1

	_, err := DefaultEngine().CalculateMovement(request)
	assertErrIs(t, err, ErrOutOfRange, "non-negative")
}
