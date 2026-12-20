package traderouter

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

var (
	b2Shanghai   = Coordinate{Longitude: 122.07, Latitude: 30.63}
	b2Rotterdam  = Coordinate{Longitude: 4.14, Latitude: 51.95}
	b2Genoa      = Coordinate{Longitude: 8.93, Latitude: 44.40}
	b2JebelAli   = Coordinate{Longitude: 55.03, Latitude: 25.01}
	b2LosAngeles = Coordinate{Longitude: -118.27, Latitude: 33.73}
	b2NewYork    = Coordinate{Longitude: -74.05, Latitude: 40.67}
	b2Singapore  = Coordinate{Longitude: 103.85, Latitude: 1.26}
	b2Melbourne  = Coordinate{Longitude: 144.93, Latitude: -37.83}
	b2Lagos      = Coordinate{Longitude: 3.41, Latitude: 6.42}
	b2Santos     = Coordinate{Longitude: -46.32, Latitude: -23.97}
)

func b2AssertResolvedAllowance(t *testing.T, passages []string, from, to Coordinate, wantCorridor string, wantFraction float64) {
	t.Helper()
	gotCorridor, gotFraction := ResolveSeaServiceAllowance(passages, from, to)
	if gotCorridor != wantCorridor || gotFraction != wantFraction {
		t.Fatalf("ResolveSeaServiceAllowance(%v, %v, %v) = (%q, %v), want (%q, %v)",
			passages, from, to, gotCorridor, gotFraction, wantCorridor, wantFraction)
	}
}

func TestSeaServiceAllowance_Resolve_ChoosesCorridorFromPassages(t *testing.T) {
	cases := []struct {
		corridor string
		fraction float64
		passages []string
	}{
		{"asia-north-europe", 0.63, []string{PassageMalacca, PassageBabalmandab, PassageSuez, PassageGibraltar}},
		{"asia-mediterranean", 1.33, []string{PassageMalacca, PassageBabalmandab, PassageSuez}},
		{"gulf-europe", 1.57, []string{PassageOrmuz, PassageBabalmandab, PassageSuez, PassageGibraltar}},
	}

	for _, tc := range cases {
		t.Run(tc.corridor, func(t *testing.T) {
			resolvedCorridor, resolvedFraction := ResolveSeaServiceAllowance(tc.passages, b2Shanghai, b2Rotterdam)
			if resolvedCorridor != tc.corridor {
				t.Fatalf("corridor = %q, want %q", resolvedCorridor, tc.corridor)
			}
			if resolvedFraction != tc.fraction {
				t.Fatalf("fraction = %v, want %v", resolvedFraction, tc.fraction)
			}
		})
	}
}

func TestSeaServiceAllowance_Resolve_PanamaCorridorNeedsAnAmericanEndPoint(t *testing.T) {
	b2AssertResolvedAllowance(t, []string{PassagePanama}, b2Shanghai, b2NewYork, "panama", 0.24)
	b2AssertResolvedAllowance(t, []string{PassagePanama}, b2NewYork, b2Shanghai, "panama", 0.24)
	// East Asia to North Europe through Panama is a Suez-avoiding Asia–Europe service, not the fitted Panama lane.
	b2AssertResolvedAllowance(t, []string{PassagePanama}, b2Shanghai, b2Rotterdam, "asia-north-europe-cape", 0.22)
	b2AssertResolvedAllowance(t, []string{PassagePanama}, b2Rotterdam, b2Shanghai, "asia-north-europe-cape", 0.22)
}

func TestSeaServiceAllowance_Resolve_RecognisesCapeRoutesBetweenAsiaOrTheGulfAndEurope(t *testing.T) {
	b2AssertResolvedAllowance(t, []string{PassageSunda, PassageSouthAfrica}, b2Shanghai, b2Rotterdam, "asia-north-europe-cape", 0.22)
	b2AssertResolvedAllowance(t, []string{PassageSouthAfrica, PassageMalacca}, b2Rotterdam, b2Shanghai, "asia-north-europe-cape", 0.22)
	b2AssertResolvedAllowance(t, []string{PassageSunda, PassageSouthAfrica, PassageGibraltar}, b2Shanghai, b2Genoa, "asia-mediterranean-cape", 0.37)
	b2AssertResolvedAllowance(t, []string{PassageOrmuz, PassageSouthAfrica}, b2JebelAli, b2Rotterdam, "gulf-europe-cape", 0.46)

	// The Cape alone does not make a Europe corridor: West Africa and Brazil keep the default.
	b2AssertResolvedAllowance(t, []string{PassageSunda, PassageSouthAfrica}, b2Shanghai, b2Lagos, "default", 0.20)
	b2AssertResolvedAllowance(t, []string{PassageSunda, PassageSouthAfrica}, b2Shanghai, b2Santos, "default", 0.20)
}

func TestSeaServiceAllowance_Resolve_ReadsThePacificAndAtlanticFromTheEndPoints(t *testing.T) {
	b2AssertResolvedAllowance(t, []string{}, b2Shanghai, b2LosAngeles, "transpacific", 0.12)
	b2AssertResolvedAllowance(t, []string{}, b2LosAngeles, b2Shanghai, "transpacific", 0.12)
	b2AssertResolvedAllowance(t, []string{}, b2Rotterdam, b2NewYork, "transatlantic", 0.80)
	b2AssertResolvedAllowance(t, []string{}, b2NewYork, b2Rotterdam, "transatlantic", 0.80)
}

func TestSeaServiceAllowance_Resolve_FallsBackToTheHistoricalDefaultForUnfittedCorridors(t *testing.T) {
	// Intra-Asia and Asia–Oceania have no observations.
	b2AssertResolvedAllowance(t, []string{PassageSunda}, b2Singapore, b2Melbourne, "default", 0.20)
	b2AssertResolvedAllowance(t, []string{}, b2Shanghai, b2Singapore, "default", 0.20)
	// Asia to the Americas through Suez and Gibraltar is unfitted too.
	b2AssertResolvedAllowance(t, []string{PassageMalacca, PassageSuez, PassageGibraltar}, b2Shanghai, b2NewYork, "default", 0.20)
	// A Mediterranean origin without Suez is not the Gulf corridor.
	b2AssertResolvedAllowance(t, []string{PassageGibraltar}, b2Genoa, b2NewYork, "transatlantic", 0.80)
	b2AssertResolvedAllowance(t, nil, b2JebelAli, b2Singapore, "default", 0.20)
}

func TestSeaServiceAllowance_Movement_SeaLegsReportTheirCorridorAndUseItsFraction(t *testing.T) {
	plan := PlanFrom(PortWaypoint("CNSHG")).ThenTo(PortWaypoint("NLRTM"), ModeSea)
	result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan error: %v", err)
	}
	sea := result.Legs[0]

	if sea.Feature.Properties.OperationalAllowanceCorridor == nil || *sea.Feature.Properties.OperationalAllowanceCorridor != "asia-north-europe" {
		t.Fatalf("OperationalAllowanceCorridor = %v, want asia-north-europe", sea.Feature.Properties.OperationalAllowanceCorridor)
	}
	if sea.Feature.Properties.OperationalAllowanceFraction == nil || *sea.Feature.Properties.OperationalAllowanceFraction != 0.63 {
		t.Fatalf("OperationalAllowanceFraction = %v, want 0.63", sea.Feature.Properties.OperationalAllowanceFraction)
	}
	almostEqual(t, sea.OperationalAllowanceHours(), sea.DurationHours()*0.63, 1e-9, "OperationalAllowanceHours")
	if sea.Feature.Properties.TraversedPassages != nil {
		t.Fatalf("expected nil TraversedPassages because the caller did not ask for passages, got %v", *sea.Feature.Properties.TraversedPassages)
	}

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	var doc struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	props := doc.Features[0].Properties
	if got, _ := props["operational_allowance_corridor"].(string); got != "asia-north-europe" {
		t.Fatalf("JSON operational_allowance_corridor = %v, want asia-north-europe", props["operational_allowance_corridor"])
	}
	if got, _ := props["operational_allowance_fraction"].(float64); got != 0.63 {
		t.Fatalf("JSON operational_allowance_fraction = %v, want 0.63", props["operational_allowance_fraction"])
	}
	if _, exists := props["traversed_passages"]; exists {
		t.Fatalf("expected traversed_passages to be absent from JSON properties")
	}
}

func TestSeaServiceAllowance_Movement_PassagesAreStillReturnedWhenAskedFor(t *testing.T) {
	plan := PlanFrom(PortWaypoint("CNSHG")).ThenTo(PortWaypoint("NLRTM"), ModeSea)
	opts := NewOptions()
	opts.ReturnPassages = true

	result, err := CalculateMovementPlan(plan, nil, opts, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan error: %v", err)
	}
	props := result.Legs[0].Feature.Properties
	if props.TraversedPassages == nil || !slices.Contains(*props.TraversedPassages, PassageSuez) {
		t.Fatalf("expected %s in TraversedPassages, got %v", PassageSuez, props.TraversedPassages)
	}
	if props.OperationalAllowanceCorridor == nil || *props.OperationalAllowanceCorridor != "asia-north-europe" {
		t.Fatalf("OperationalAllowanceCorridor = %v, want asia-north-europe", props.OperationalAllowanceCorridor)
	}
}

func TestSeaServiceAllowance_Movement_ARequestFractionOverridesEveryCorridor(t *testing.T) {
	legs, err := ParseMovement("Port CNSHG to Port NLRTM Sea")
	if err != nil {
		t.Fatalf("ParseMovement error: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.SeaOperationalAllowance = f64Ptr(0.5)

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement error: %v", err)
	}
	sea := res.Legs[0]

	if sea.Feature.Properties.OperationalAllowanceCorridor == nil || *sea.Feature.Properties.OperationalAllowanceCorridor != "override" {
		t.Fatalf("OperationalAllowanceCorridor = %v, want override", sea.Feature.Properties.OperationalAllowanceCorridor)
	}
	if sea.Feature.Properties.OperationalAllowanceFraction == nil || *sea.Feature.Properties.OperationalAllowanceFraction != 0.5 {
		t.Fatalf("OperationalAllowanceFraction = %v, want 0.5", sea.Feature.Properties.OperationalAllowanceFraction)
	}
	almostEqual(t, sea.OperationalAllowanceHours(), sea.DurationHours()*0.5, 1e-9, "override OperationalAllowanceHours")
}

func TestSeaServiceAllowance_Movement_CorridorFractionsMatchTheObservedLanesWithinFourDays(t *testing.T) {
	// Observed port-to-port medians, berth departure to berth arrival, legs departing 2025–26.
	// Corridor fraction plus travelling time at 16 knots should land within four days of each.
	observedDays := []struct {
		from     string
		to       string
		observed float64
	}{
		{"CNSHG", "NLRTM", 45.6},
		{"CNSHG", "ITGOA", 53.8},
		{"AEJEA", "NLRTM", 42.1},
		{"CNSHG", "USLAX", 15.2},
		{"NLRTM", "USNYC", 15.6},
	}

	for _, lane := range observedDays {
		plan := PlanFrom(PortWaypoint(lane.from)).ThenTo(PortWaypoint(lane.to), ModeSea)
		res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("%s->%s CalculateMovementPlan error: %v", lane.from, lane.to, err)
		}
		sea := res.Legs[0]
		modelledDays := (sea.DurationHours() + sea.OperationalAllowanceHours()) / 24.0
		almostEqual(t, modelledDays, lane.observed, 4.0, lane.from+" to "+lane.to+" should follow the fitted corridor")
	}
}

func TestSeaServiceAllowance_Movement_AsiaToEuropeAvoidingSuezUsesTheCapeCorridor(t *testing.T) {
	cases := []struct {
		name            string
		restrictions    []string
		expectedPassage string
	}{
		{"avoid_suez_via_panama", []string{PassageNorthwest, PassageSuez}, PassagePanama},
		{"avoid_suez_and_panama_via_cape", []string{PassageNorthwest, PassageSuez, PassagePanama}, PassageSouthAfrica},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := PlanFrom(PortWaypoint("CNSHG")).ThenTo(PortWaypoint("NLRTM"), ModeSea)
			opts := NewOptions()
			opts.AddRestrictions(tc.restrictions...)
			opts.ReturnPassages = true

			res, err := CalculateMovementPlan(plan, nil, opts, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementPlan error: %v", err)
			}
			sea := res.Legs[0]
			props := sea.Feature.Properties

			if props.TraversedPassages == nil {
				t.Fatalf("expected non-nil TraversedPassages")
			}
			if !slices.Contains(*props.TraversedPassages, tc.expectedPassage) {
				t.Fatalf("expected %s in %v", tc.expectedPassage, *props.TraversedPassages)
			}
			if slices.Contains(*props.TraversedPassages, PassageSuez) {
				t.Fatalf("did not expect %s in %v", PassageSuez, *props.TraversedPassages)
			}
			if props.OperationalAllowanceCorridor == nil || *props.OperationalAllowanceCorridor != "asia-north-europe-cape" {
				t.Fatalf("OperationalAllowanceCorridor = %v, want asia-north-europe-cape", props.OperationalAllowanceCorridor)
			}
			if props.OperationalAllowanceFraction == nil || *props.OperationalAllowanceFraction != 0.22 {
				t.Fatalf("OperationalAllowanceFraction = %v, want 0.22", props.OperationalAllowanceFraction)
			}
		})
	}
}

func TestSeaServiceAllowance_Movement_CapeCorridorFractionsMatchTheObservedLanesWithinFiveDays(t *testing.T) {
	// The same 2025–26 observed medians, modelled on the Cape route. The two Mediterranean lanes sit
	// either side of their corridor median, which leaves each about five days out.
	observedDays := []struct {
		from     string
		to       string
		observed float64
	}{
		{"CNSHG", "NLRTM", 45.5},
		{"CNSHG", "DEHAM", 44.0},
		{"CNSHG", "ITGOA", 53.6},
		{"CNSHG", "GRPIR", 45.9},
		{"AEJEA", "NLRTM", 42.2},
	}

	opts := NewOptions()
	opts.AddRestrictions(PassageNorthwest, PassageSuez, PassagePanama)

	for _, lane := range observedDays {
		plan := PlanFrom(PortWaypoint(lane.from)).ThenTo(PortWaypoint(lane.to), ModeSea)
		res, err := CalculateMovementPlan(plan, nil, opts, nil, nil, nil)
		if err != nil {
			t.Fatalf("%s->%s CalculateMovementPlan error: %v", lane.from, lane.to, err)
		}
		sea := res.Legs[0]
		modelledDays := (sea.DurationHours() + sea.OperationalAllowanceHours()) / 24.0

		corridor := sea.Feature.Properties.OperationalAllowanceCorridor
		if corridor == nil || !strings.HasSuffix(*corridor, "-cape") {
			t.Fatalf("%s->%s OperationalAllowanceCorridor = %v, want suffix -cape", lane.from, lane.to, corridor)
		}
		almostEqual(t, modelledDays, lane.observed, 5.0, lane.from+" to "+lane.to+" round the Cape should follow the fitted corridor")
	}
}
