package traderouter

import (
	"testing"
)

func TestMovementPlan_FluentPlan_BuildsTypedContinuousLegs(t *testing.T) {
	origin := PlanFrom(PlaceWaypoint("GBLGW"))
	pickup := origin.PickupTo(PortWaypoint("GBFXT"), ModeRoad)
	plan := pickup.
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea).
		DeliverTo(PlaceWaypoint("AUMRS"), ModeRoad)

	if origin.Err() != nil {
		t.Fatalf("origin.Err() = %v", origin.Err())
	}
	if pickup.Err() != nil {
		t.Fatalf("pickup.Err() = %v", pickup.Err())
	}
	if plan.Err() != nil {
		t.Fatalf("plan.Err() = %v", plan.Err())
	}

	if got := len(origin.Legs()); got != 0 {
		t.Fatalf("movement plans are immutable: origin.Legs() len = %d, want 0", got)
	}
	if got := len(pickup.Legs()); got != 1 {
		t.Fatalf("pickup.Legs() len = %d, want 1", got)
	}

	legs := plan.Legs()
	if len(legs) != 4 {
		t.Fatalf("plan.Legs() len = %d, want 4", len(legs))
	}

	wantKinds := []LegKind{LegPickup, LegMain, LegMain, LegDelivery}
	wantModes := []TransportMode{ModeRoad, ModeSea, ModeSea, ModeRoad}
	for i := range legs {
		if legs[i].Kind != wantKinds[i] {
			t.Fatalf("leg[%d].Kind = %v, want %v", i, legs[i].Kind, wantKinds[i])
		}
		if legs[i].Mode != wantModes[i] {
			t.Fatalf("leg[%d].Mode = %v, want %v", i, legs[i].Mode, wantModes[i])
		}
	}

	if legs[1].From.Code != "GBFXT" {
		t.Fatalf("legs[1].From.Code = %q, want GBFXT", legs[1].From.Code)
	}
	if legs[1].To.Code != "SGSIN" {
		t.Fatalf("legs[1].To.Code = %q, want SGSIN", legs[1].To.Code)
	}
	if legs[1].FromKind != WaypointPort {
		t.Fatalf("legs[1].FromKind = %v, want WaypointPort", legs[1].FromKind)
	}
	if legs[1].ToKind != WaypointPort {
		t.Fatalf("legs[1].ToKind = %v, want WaypointPort", legs[1].ToKind)
	}
}

func TestMovementPlan_FluentPlan_CalculatesThroughThePublicApi(t *testing.T) {
	plan := PlanFrom(PortWaypoint("GBFXT")).
		ThenTo(PortWaypoint("SGSIN"), ModeSea)

	result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}

	if len(result.Legs) != 1 {
		t.Fatalf("len(result.Legs) = %d, want 1", len(result.Legs))
	}
	if result.Legs[0].Length() <= 15000.0 {
		t.Fatalf("result.Legs[0].Length() = %v, want > 15000.0", result.Legs[0].Length())
	}
}

func TestMovementPlan_FluentPlan_ProtectsPickupAndDeliveryOrdering(t *testing.T) {
	mainCarriage := PlanFrom(PortWaypoint("GBFXT")).
		ThenTo(PortWaypoint("SGSIN"), ModeSea)
	completed := mainCarriage.DeliverTo(PlaceWaypoint("SGSIN"), ModeRoad)

	latePickup := mainCarriage.PickupTo(PortWaypoint("AUMEL"), ModeSea)
	afterDelivery := completed.ThenTo(PortWaypoint("AUMEL"), ModeSea)

	assertErrIs(t, latePickup.Err(), ErrInvalidOperation, "first leg")
	assertErrIs(t, afterDelivery.Err(), ErrInvalidOperation, "after the delivery leg")

	_, err := CalculateMovementPlan(latePickup, nil, nil, nil, nil, nil)
	assertErrIs(t, err, ErrInvalidOperation, "first leg")
	_, err = CalculateMovementPlan(afterDelivery, nil, nil, nil, nil, nil)
	assertErrIs(t, err, ErrInvalidOperation, "after the delivery leg")
}
