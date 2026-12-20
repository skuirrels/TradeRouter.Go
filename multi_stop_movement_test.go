package traderouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

const b7MultiStopPrecision = 1e-6

// Two pickup runs into Felixstowe, sea to Shanghai, two delivery runs out of Shanghai.
func b7ConsolidationPlan(kgA, kgB, kgC *float64) *MovementPlan {
	return PlanFromPickups(
		// Run 1: single collection, GBMNC straight to the hub
		CollectFrom(PlaceWaypoint("GBMNC"), kgA, nil).
			To(PortWaypoint("GBFXT"), ModeRoad),
		// Run 2: milk run, collects at GBBHM, then GBCVT, then to the hub
		CollectFrom(PlaceWaypoint("GBBHM"), kgB, nil).
			ThenCollectFrom(PlaceWaypoint("GBCVT"), ModeRoad, kgC, nil).
			To(PortWaypoint("GBFXT"), ModeRoad),
	).
		// Main carriage from the hub
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverToEach(
			// Run 1: single drop, CNSHA straight to CNSZX
			DropAt(PlaceWaypoint("CNSZX"), ModeRoad, nil, nil),
			// Run 2: multi-drop, CNSHA to CNHGH, then on to CNNGB
			DropAt(PlaceWaypoint("CNHGH"), ModeRoad, nil, nil).
				ThenDropAt(PlaceWaypoint("CNNGB"), ModeRoad, nil, nil),
		)
}

func b7DefaultConsolidationPlan() *MovementPlan {
	return b7ConsolidationPlan(Kg(450), Kg(1200), Kg(830))
}

func b7CalculatePlan(plan *MovementPlan, cargoTonnes, cargoTeu *float64) (*MovementResult, error) {
	if plan.Err() != nil {
		return nil, plan.Err()
	}
	req := NewMovementRequest(plan.Legs()...)
	req.CargoTonnes = cargoTonnes
	req.CargoTeu = cargoTeu
	return DefaultEngine().CalculateMovement(req)
}

func b7FmtOptStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func b7FmtOptFloat(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

type b7CountingRoadProvider struct {
	calls int
}

func (p *b7CountingRoadProvider) Route(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
	p.calls++
	return &RoadRouteResult{Status: RoadRouteUnavailable, Source: "counting"}, nil
}

func TestMultiStop_FromPickupsAndDeliverToEach_BuildOneLegPerStopWithRunsAndStopCargo(t *testing.T) {
	plan := b7DefaultConsolidationPlan()
	if plan.Err() != nil {
		t.Fatalf("plan.Err() = %v", plan.Err())
	}
	legs := plan.Legs()
	want := []string{
		"Pickup 1 GBMNC-GBFXT Road 450",
		"Pickup 2 GBBHM-GBCVT Road 1200",
		"Pickup 2 GBCVT-GBFXT Road 830",
		"Main  GBFXT-CNSHA Sea ",
		"Delivery 1 CNSHA-CNSZX Road ",
		"Delivery 2 CNSHA-CNHGH Road ",
		"Delivery 2 CNHGH-CNNGB Road ",
	}
	if len(legs) != len(want) {
		t.Fatalf("len(legs) = %d, want %d", len(legs), len(want))
	}
	for i, leg := range legs {
		got := fmt.Sprintf("%s %s %s-%s %s %s", leg.Kind, b7FmtOptStr(leg.Run), leg.From.Code, leg.To.Code, leg.Mode, b7FmtOptFloat(leg.StopKg))
		if got != want[i] {
			t.Fatalf("leg[%d] = %q, want %q", i, got, want[i])
		}
	}
	if legs[0].FromKind != WaypointPlace {
		t.Fatalf("legs[0].FromKind = %v, want WaypointPlace", legs[0].FromKind)
	}
	if legs[0].ToKind != WaypointPort {
		t.Fatalf("legs[0].ToKind = %v, want WaypointPort", legs[0].ToKind)
	}
	if legs[4].FromKind != WaypointPort {
		t.Fatalf("legs[4].FromKind = %v, want WaypointPort", legs[4].FromKind)
	}
}

func TestMultiStop_CalculateMovement_LoadGrowsAlongMilkRunAndMainCarriesEverythingCollected(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	wantKg := []float64{450.0, 1200.0, 2030.0, 2480.0}
	for i, w := range wantKg {
		if result.Legs[i].CargoKg == nil || *result.Legs[i].CargoKg != w {
			t.Fatalf("legs[%d].CargoKg = %v, want %v", i, result.Legs[i].CargoKg, w)
		}
	}
	if result.Legs[3].Co2eBasis() != "tonnes" {
		t.Fatalf("legs[3].Co2eBasis() = %q, want tonnes", result.Legs[3].Co2eBasis())
	}
	almostEqual(t, *result.Legs[0].Co2eKg(), result.Legs[0].Co2eKgPerTonne()*0.45, b7MultiStopPrecision, "leg[0] Co2eKg")
}

func TestMultiStop_CalculateMovement_DeliveryStopsWithoutWeightShareMainCarriageEqually(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	share := 2480.0 / 3.0
	almostEqual(t, *result.Legs[4].CargoKg, share, b7MultiStopPrecision, "legs[4].CargoKg")
	almostEqual(t, *result.Legs[5].CargoKg, 2*share, b7MultiStopPrecision, "the multi-drop leaves the hub with both drops")
	almostEqual(t, *result.Legs[6].CargoKg, share, b7MultiStopPrecision, "legs[6].CargoKg")

	for i := 4; i < len(result.Legs); i++ {
		if result.Legs[i].Co2eBasis() != "even_split" {
			t.Fatalf("legs[%d].Co2eBasis() = %q, want even_split", i, result.Legs[i].Co2eBasis())
		}
	}
	for i := 0; i < 4; i++ {
		if result.Legs[i].Co2eBasis() == "even_split" {
			t.Fatalf("legs[%d].Co2eBasis() should not be even_split", i)
		}
	}
}

func TestMultiStop_CalculateMovement_SeparatePickupsWithOnlyATotalWeightShareItEqually(t *testing.T) {
	plan := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBBHM"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBCVT"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
	).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverTo(PlaceWaypoint("CNSZX"), ModeRoad)

	result, err := b7CalculatePlan(plan, f64Ptr(2.48), nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	for i := 0; i < 3; i++ {
		almostEqual(t, *result.Legs[i].CargoKg, 2480.0/3.0, b7MultiStopPrecision, fmt.Sprintf("legs[%d].CargoKg", i))
		if result.Legs[i].Co2eBasis() != "even_split" {
			t.Fatalf("legs[%d].Co2eBasis() = %q, want even_split", i, result.Legs[i].Co2eBasis())
		}
	}
	almostEqual(t, *result.Legs[3].CargoKg, 2480.0, b7MultiStopPrecision, "legs[3].CargoKg")
	if result.Legs[3].Feature.Properties.CargoKg != nil {
		t.Fatalf("main carriage uses the movement's cargo as before: Feature.Properties.CargoKg should be nil")
	}
	if result.Legs[4].Co2eBasis() != "tonnes" {
		t.Fatalf("a single delivery keeps the movement's cargo: Co2eBasis = %q", result.Legs[4].Co2eBasis())
	}
	if result.Legs[4].Feature.Properties.CargoKg != nil {
		t.Fatalf("legs[4].Feature.Properties.CargoKg should be nil")
	}
}

func TestMultiStop_CalculateMovement_MissingStopWeightsShareTheRemainder(t *testing.T) {
	result, err := b7CalculatePlan(b7ConsolidationPlan(Kg(450), nil, Kg(830)), f64Ptr(2.48), nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	almostEqual(t, *result.Legs[1].CargoKg, 1200.0, b7MultiStopPrecision, "legs[1].CargoKg")
	if result.Legs[1].Co2eBasis() != "even_split" {
		t.Fatalf("legs[1].Co2eBasis() = %q, want even_split", result.Legs[1].Co2eBasis())
	}
	almostEqual(t, *result.Legs[2].CargoKg, 2030.0, b7MultiStopPrecision, "legs[2].CargoKg")
	if result.Legs[0].Co2eBasis() != "tonnes" {
		t.Fatalf("legs[0].Co2eBasis() = %q, want tonnes", result.Legs[0].Co2eBasis())
	}
}

func TestMultiStop_CalculateMovement_RejectsStopWeightsAboveTheMovementWeight(t *testing.T) {
	_, err := b7CalculatePlan(b7DefaultConsolidationPlan(), f64Ptr(2.0), nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "The pickup stops add up to 2,480 kg, more than the 2,000 kg the movement carries."
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_RejectsMissingStopWeightsWithNoTotalToShare(t *testing.T) {
	_, err := b7CalculatePlan(b7ConsolidationPlan(Kg(450), nil, Kg(830)), nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "1 pickup stop has no weight, and the movement has no total weight"
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_RejectsDeliveriesAboveWhatWasCollected(t *testing.T) {
	plan := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), Kg(500), nil).To(PortWaypoint("GBFXT"), ModeRoad),
	).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverToEach(
			DropAt(PlaceWaypoint("CNSZX"), ModeRoad, Kg(400), nil),
			DropAt(PlaceWaypoint("CNHGH"), ModeRoad, Kg(300), nil),
		)

	_, err := b7CalculatePlan(plan, nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "The delivery stops add up to 700 kg, more than the 500 kg the movement carries."
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_EstimatedPickupWeightDoesNotLimitDeliveries(t *testing.T) {
	// Only a TEU count is known, so the pickups share an estimate of 10 t; the stated deliveries add up to more.
	plan := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBBHM"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
	).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverToEach(
			DropAt(PlaceWaypoint("CNHGH"), ModeRoad, Kg(7000), nil),
			DropAt(PlaceWaypoint("CNNKG"), ModeRoad, Kg(5000), nil),
		)

	result, err := b7CalculatePlan(plan, nil, f64Ptr(1))
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	almostEqual(t, *result.Legs[0].CargoKg, 5000.0, b7MultiStopPrecision, "legs[0].CargoKg")
	if *result.Legs[3].CargoKg != 7000.0 {
		t.Fatalf("legs[3].CargoKg = %v, want 7000.0", *result.Legs[3].CargoKg)
	}
	if *result.Legs[4].CargoKg != 5000.0 {
		t.Fatalf("legs[4].CargoKg = %v, want 5000.0", *result.Legs[4].CargoKg)
	}
}

func TestMultiStop_CalculateMovement_RejectsStopsLeftWithNothingToCarry(t *testing.T) {
	_, err := b7CalculatePlan(b7ConsolidationPlan(Kg(450), nil, Kg(2030)), f64Ptr(2.48), nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "The pickup stops with a weight add up to 2,480 kg, leaving nothing of the 2,480 kg the movement carries for 1 stop without one."
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_RejectsPickupRunsThatMissEachOtherBeforeCallingTheProvider(t *testing.T) {
	provider := &b7CountingRoadProvider{}
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "GBMNC"), To: b7MustLocCode(t, "GBFXT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("1")},
		&MovementLeg{From: b7MustLocCode(t, "GBBHM"), To: b7MustLocCode(t, "GBSOU"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("2")},
	)
	req.RoadRouteProvider = provider

	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	assertErrIs(t, err, ErrInvalidArgument, "Every pickup run must end at the same place.")
	if provider.calls != 0 {
		t.Fatalf("provider.calls = %d, want 0", provider.calls)
	}
}

func TestMultiStop_CalculateMovement_TimeFollowsTheSlowestRunsAndDistanceCountsEveryLeg(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	var slowestPickup, slowestDelivery *RunResult
	for _, run := range result.Runs {
		if run.Kind == LegPickup && (slowestPickup == nil || run.TransitHours > slowestPickup.TransitHours) {
			slowestPickup = run
		}
		if run.Kind == LegDelivery && (slowestDelivery == nil || run.TransitHours > slowestDelivery.TransitHours) {
			slowestDelivery = run
		}
	}
	var expected []*LegResult
	expected = append(expected, slowestPickup.Legs...)
	expected = append(expected, result.Legs[3])
	expected = append(expected, slowestDelivery.Legs...)

	if len(result.CriticalPath) != len(expected) {
		t.Fatalf("CriticalPath len = %d, want %d", len(result.CriticalPath), len(expected))
	}
	for i, leg := range expected {
		if result.CriticalPath[i] != leg.Sequence {
			t.Fatalf("CriticalPath[%d] = %d, want %d", i, result.CriticalPath[i], leg.Sequence)
		}
	}
	if len(result.CriticalPath) >= len(result.Legs) {
		t.Fatalf("CriticalPath len %d should be < Legs len %d", len(result.CriticalPath), len(result.Legs))
	}

	var expTransit, expDur, expLen, expCo2 float64
	for _, leg := range expected {
		expTransit += leg.TransitHours()
		expDur += leg.DurationHours()
	}
	for _, leg := range result.Legs {
		expLen += leg.Length()
		if leg.Co2eKg() != nil {
			expCo2 += *leg.Co2eKg()
		}
	}

	almostEqual(t, result.TotalTransitHours, expTransit, b7MultiStopPrecision, "TotalTransitHours")
	almostEqual(t, result.TotalDurationHours, expDur, b7MultiStopPrecision, "TotalDurationHours")
	almostEqual(t, result.TotalLength, expLen, b7MultiStopPrecision, "TotalLength")
	almostEqual(t, *result.TotalCo2eKg, expCo2, b7MultiStopPrecision, "TotalCo2eKg")
}

func TestMultiStop_CalculateMovement_CO2ePerTonneFollowsTheHighestEmittingRunOnEachSide(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	var pickup, delivery float64
	for _, run := range result.Runs {
		if run.Kind == LegPickup && run.Co2eKgPerTonne > pickup {
			pickup = run.Co2eKgPerTonne
		}
		if run.Kind == LegDelivery && run.Co2eKgPerTonne > delivery {
			delivery = run.Co2eKgPerTonne
		}
	}

	almostEqual(t, result.TotalCo2eKgPerTonne, pickup+result.Legs[3].Co2eKgPerTonne()+delivery, b7MultiStopPrecision, "TotalCo2eKgPerTonne")
}

func TestMultiStop_CalculateMovement_ReportsEachRun(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	want := []string{"Pickup 1 1", "Pickup 2 2", "Delivery 1 1", "Delivery 2 2"}
	if len(result.Runs) != len(want) {
		t.Fatalf("len(Runs) = %d, want %d", len(result.Runs), len(want))
	}
	for i, run := range result.Runs {
		got := fmt.Sprintf("%s %s %d", run.Kind, b7FmtOptStr(run.Name), len(run.Legs))
		if got != want[i] {
			t.Fatalf("run[%d] = %q, want %q", i, got, want[i])
		}
	}
	almostEqual(t, result.Runs[1].Length, result.Legs[1].Length()+result.Legs[2].Length(), b7MultiStopPrecision, "Runs[1].Length")
	almostEqual(t, *result.Runs[1].Co2eKg, *result.Legs[1].Co2eKg()+*result.Legs[2].Co2eKg(), b7MultiStopPrecision, "Runs[1].Co2eKg")
}

func TestMultiStop_CalculateMovement_WritesRunAndLoadOnlyForRunLegs(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var doc struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if got, _ := doc.Features[2].Properties["run"].(string); got != "2" {
		t.Fatalf("features[2].properties.run = %v, want '2'", doc.Features[2].Properties["run"])
	}
	almostEqual(t, doc.Features[2].Properties["cargo_kg"].(float64), 2030.0, b7MultiStopPrecision, "features[2].properties.cargo_kg")
	if _, exists := doc.Features[3].Properties["run"]; exists {
		t.Fatalf("features[3].properties should not have 'run'")
	}
}

func TestMultiStop_CalculateMovement_SingleChainJsonHasNoRunOrLoad(t *testing.T) {
	plan := PlanFrom(PlaceWaypoint("GBMNC")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverTo(PlaceWaypoint("CNSZX"), ModeRoad)

	result, err := b7CalculatePlan(plan, f64Ptr(2.48), nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}

	if strings.Contains(rawJSON, `"run"`) || strings.Contains(rawJSON, "cargo_kg") || strings.Contains(rawJSON, "even_split") {
		t.Fatalf("single chain JSON should not contain run, cargo_kg, or even_split")
	}
	wantCP := []int{1, 2, 3}
	if len(result.CriticalPath) != len(wantCP) {
		t.Fatalf("CriticalPath = %v, want %v", result.CriticalPath, wantCP)
	}
	for i := range wantCP {
		if result.CriticalPath[i] != wantCP[i] {
			t.Fatalf("CriticalPath = %v, want %v", result.CriticalPath, wantCP)
		}
	}
	var sumTransit float64
	for _, leg := range result.Legs {
		sumTransit += leg.TransitHours()
		almostEqual(t, *leg.CargoKg, 2480.0, b7MultiStopPrecision, "leg.CargoKg")
	}
	if result.TotalTransitHours != sumTransit {
		t.Fatalf("TotalTransitHours = %v, want %v", result.TotalTransitHours, sumTransit)
	}
}

func TestMultiStop_RepeatedPickupToAndDeliverTo_BuildAMilkRunAndAMultiDrop(t *testing.T) {
	plan := PlanFrom(PlaceWaypoint("GBBHM")).
		PickupTo(PlaceWaypoint("GBCVT"), ModeRoad).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverTo(PlaceWaypoint("CNHGH"), ModeRoad).
		DeliverTo(PlaceWaypoint("CNNGB"), ModeRoad)

	result, err := b7CalculatePlan(plan, f64Ptr(2.0), nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	if len(result.Runs) != 2 || len(result.Runs[0].Legs) != 2 || len(result.Runs[1].Legs) != 2 {
		t.Fatalf("expected 2 runs of 2 legs each, got %d runs", len(result.Runs))
	}
	wantCP := []int{1, 2, 3, 4, 5}
	if len(result.CriticalPath) != len(wantCP) {
		t.Fatalf("CriticalPath = %v, want %v", result.CriticalPath, wantCP)
	}
	for i := range wantCP {
		if result.CriticalPath[i] != wantCP[i] {
			t.Fatalf("CriticalPath = %v, want %v", result.CriticalPath, wantCP)
		}
	}
	wantKg := []float64{1000.0, 2000.0, 2000.0, 2000.0, 1000.0}
	for i, w := range wantKg {
		if result.Legs[i].CargoKg == nil || *result.Legs[i].CargoKg != w {
			t.Fatalf("legs[%d].CargoKg = %v, want %v", i, result.Legs[i].CargoKg, w)
		}
	}
}

func TestMultiStop_FluentPlan_RejectsOutOfOrderRuns(t *testing.T) {
	pickups := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
	)
	delivered := pickups.ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverToEach(DropAt(PlaceWaypoint("CNSZX"), ModeRoad, nil, nil))

	pickupAfterRuns := pickups.PickupTo(PortWaypoint("GBLGP"), ModeRoad)
	deliverAfterRuns := delivered.DeliverTo(PlaceWaypoint("CNHGH"), ModeRoad)
	mainAfterRuns := delivered.ThenTo(PortWaypoint("SGSIN"), ModeSea)
	differentHubs := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), nil, nil).To(PortWaypoint("GBFXT"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBBHM"), nil, nil).To(PortWaypoint("GBSOU"), ModeRoad),
	)
	noHub := PlanFromPickups(CollectFrom(PlaceWaypoint("GBMNC"), nil, nil))

	assertErrIs(t, pickupAfterRuns.Err(), ErrInvalidOperation, "")
	assertErrIs(t, deliverAfterRuns.Err(), ErrInvalidOperation, "after the delivery leg")
	assertErrIs(t, mainAfterRuns.Err(), ErrInvalidOperation, "after the delivery leg")

	if !errors.Is(differentHubs.Err(), ErrInvalidArgument) || !strings.HasPrefix(differentHubs.Err().Error(), "Pickup run 2 ends at GBSOU, but pickup run 1 ends at GBFXT.") {
		t.Fatalf("differentHubs.Err() = %v", differentHubs.Err())
	}
	if !errors.Is(noHub.Err(), ErrInvalidArgument) || !strings.HasPrefix(noHub.Err().Error(), "Pickup run 1 has no hub.") {
		t.Fatalf("noHub.Err() = %v", noHub.Err())
	}
}

func TestMultiStop_CalculateMovement_RejectsAPickupRunThatMissesTheHub(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "GBMNC"), To: b7MustLocCode(t, "GBFXT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("1")},
		&MovementLeg{From: b7MustLocCode(t, "GBBHM"), To: b7MustLocCode(t, "GBSOU"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("2")},
		&MovementLeg{From: b7MustLocCode(t, "GBFXT"), To: b7MustLocCode(t, "CNSHA"), Mode: ModeSea, Kind: LegMain},
	)

	_, err := DefaultEngine().CalculateMovement(req)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "Leg 3 starts at GBFXT, but leg 2 ends at GBSOU. Every pickup run must end"
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_RejectsARunWhoseLegsAreSplit(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "GBBHM"), To: b7MustLocCode(t, "GBCVT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("A")},
		&MovementLeg{From: b7MustLocCode(t, "GBMNC"), To: b7MustLocCode(t, "GBFXT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("B")},
		&MovementLeg{From: b7MustLocCode(t, "GBCVT"), To: b7MustLocCode(t, "GBFXT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("A")},
	)

	_, err := DefaultEngine().CalculateMovement(req)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := `The legs of pickup run "A" must be consecutive`
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_PickupRunsWithoutMainCarriageMustMeet(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{From: b7MustLocCode(t, "GBMNC"), To: b7MustLocCode(t, "GBFXT"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("1")},
		&MovementLeg{From: b7MustLocCode(t, "GBBHM"), To: b7MustLocCode(t, "GBSOU"), Mode: ModeRoad, Kind: LegPickup, Run: strPtr("2")},
	)

	_, err := DefaultEngine().CalculateMovement(req)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	wantPrefix := "Leg 2 ends at GBSOU, but leg 1 ends at GBFXT. Every pickup run must end at the same place."
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("error = %q, want prefix %q", err.Error(), wantPrefix)
	}
}

func TestMultiStop_CalculateMovement_CrossDockJoinsPickupRunsToDeliveryRuns(t *testing.T) {
	plan := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), Kg(300), nil).To(PlaceWaypoint("GBBHM"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBLBA"), Kg(200), nil).To(PlaceWaypoint("GBBHM"), ModeRoad),
	).DeliverToEach(
		DropAt(PlaceWaypoint("GBCVT"), ModeRoad, Kg(500), nil),
	)

	result, err := b7CalculatePlan(plan, nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	wantKg := []float64{300.0, 200.0, 500.0}
	for i, w := range wantKg {
		if result.Legs[i].CargoKg == nil || *result.Legs[i].CargoKg != w {
			t.Fatalf("legs[%d].CargoKg = %v, want %v", i, result.Legs[i].CargoKg, w)
		}
	}
	if len(result.CriticalPath) != 2 {
		t.Fatalf("len(CriticalPath) = %d, want 2", len(result.CriticalPath))
	}
}

func TestMultiStop_CalculateMovement_FullContainerDropIsChargedPerContainer(t *testing.T) {
	plan := PlanFrom(PortWaypoint("GBFXT")).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverToEach(
			DropAt(PlaceWaypoint("CNSZX"), ModeRoad, Kg(4000), Teu(1)),
			DropAt(PlaceWaypoint("CNHGH"), ModeRoad, Kg(500), nil),
		)

	result, err := b7CalculatePlan(plan, f64Ptr(4.5), f64Ptr(1))
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}

	if result.Legs[1].CargoTeu == nil || *result.Legs[1].CargoTeu != 1.0 {
		t.Fatalf("legs[1].CargoTeu = %v, want 1.0", result.Legs[1].CargoTeu)
	}
	if result.Legs[1].Co2eBasis() != "teu_average_weight" {
		t.Fatalf("a 4 t box still takes a whole truck slot: legs[1].Co2eBasis() = %q", result.Legs[1].Co2eBasis())
	}
	if result.Legs[2].CargoTeu != nil {
		t.Fatalf("loose cargo carries no container: legs[2].CargoTeu = %v", *result.Legs[2].CargoTeu)
	}
	if result.Legs[2].Co2eBasis() != "tonnes" {
		t.Fatalf("legs[2].Co2eBasis() = %q, want tonnes", result.Legs[2].Co2eBasis())
	}
}

func TestMultiStop_Parser_ReadsRunLabelsAndStopCargo(t *testing.T) {
	text := strings.Join([]string{
		"Pickup[A] Place GBMNC to Port GBFXT Road 450 kg",
		"Pickup[B] GBBHM to GBCVT Road 1,200 kg",
		"Pickup[B] GBCVT to Port GBFXT Road 830.5 kg",
		"Port GBFXT to Port CNSHA Sea",
		"Delivery[1] CNSHA to CNSZX Road 1 TEU",
		"Delivery CNSHA to CNHGH Road 2 kg 0.5 TEU",
	}, "\n")

	legs, err := ParseMovement(text)
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	want := []string{
		"Pickup A 450 ",
		"Pickup B 1200 ",
		"Pickup B 830.5 ",
		"Main   ",
		"Delivery 1  1",
		"Delivery  2 0.5",
	}
	if len(legs) != len(want) {
		t.Fatalf("len(legs) = %d, want %d", len(legs), len(want))
	}
	for i, leg := range legs {
		got := fmt.Sprintf("%s %s %s %s", leg.Kind, b7FmtOptStr(leg.Run), b7FmtOptFloat(leg.StopKg), b7FmtOptFloat(leg.StopTeu))
		if got != want[i] {
			t.Fatalf("leg[%d] = %q, want %q", i, got, want[i])
		}
	}
	if got := legs[0].String(); got != "Pickup[A] GBMNC to GBFXT Road" {
		t.Fatalf("legs[0].String() = %q, want 'Pickup[A] GBMNC to GBFXT Road'", got)
	}
}

func TestMultiStop_Parser_AcceptsTeuBeforeWeightAndRejectsBadAmounts(t *testing.T) {
	legs, err := ParseMovement("Delivery[1] CNSHA to CNSZX Road 1 TEU 4,000 kg")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	leg := legs[0]
	if leg.StopTeu == nil || *leg.StopTeu != 1.0 {
		t.Fatalf("StopTeu = %v, want 1.0", leg.StopTeu)
	}
	if leg.StopKg == nil || *leg.StopKg != 4000.0 {
		t.Fatalf("StopKg = %v, want 4000.0", leg.StopKg)
	}

	_, err = ParseMovement("Pickup[A] GBMNC to GBFXT Road 12,00 kg")
	if !errors.Is(err, ErrFormat) || !strings.HasPrefix(err.Error(), "Line 1 is not a recognised leg") {
		t.Fatalf("misplacedComma err = %v", err)
	}

	_, err = ParseMovement("Pickup[A] GBMNC to GBFXT Road 450 kg 1 TEU 200 kg")
	if !errors.Is(err, ErrFormat) || !strings.HasPrefix(err.Error(), "Line 1 gives a stop weight twice") {
		t.Fatalf("twoWeights err = %v", err)
	}
}

func TestMultiStop_Parser_RejectsAWhitespacePaddedLineQuickly(t *testing.T) {
	padded := "Pickup GBMNC to GBFXT Road 450" + strings.Repeat(" ", 40000) + "kg" + strings.Repeat(" ", 40000) + "x"

	start := time.Now()
	leg := TryParseMovementLine(padded)
	elapsed := time.Since(start)

	if leg != nil {
		t.Fatalf("expected nil for invalid padded line, got %+v", leg)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("the pattern must not backtrack over runs of spaces: took %v", elapsed)
	}

	okLeg := TryParseMovementLine("Pickup[A]   GBMNC \t to  GBFXT   Road  450   kg")
	if okLeg == nil || okLeg.StopKg == nil || *okLeg.StopKg != 450.0 {
		t.Fatalf("unexpected parsed leg: %+v", okLeg)
	}
}

func TestMultiStop_ToText_LabelsRunsAndNamesTheCriticalPath(t *testing.T) {
	result, err := b7CalculatePlan(b7DefaultConsolidationPlan(), nil, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	text := result.ToText(true)

	mustContain := []string{
		"Pickup[2]",
		"Delivery[1]",
		"even_split",
		"Critical path  = legs ",
		"CO2e per tonne × the load each leg carries",
		"Delivery[1] Road",
	}
	for _, want := range mustContain {
		if !strings.Contains(text, want) {
			t.Errorf("expected text to contain %q\nfull text:\n%s", want, text)
		}
	}
}
