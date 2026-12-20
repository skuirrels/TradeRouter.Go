package traderouter

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

var (
	b6EstFrom = ResolvedLocation{
		Code:         "FROM",
		Name:         "From",
		Coordinate:   Coordinate{Longitude: 0, Latitude: 0},
		Source:       "test",
		HasFunctions: true,
		Functions:    FuncRoadTerminal,
	}
	b6EstTo = ResolvedLocation{
		Code:         "TO",
		Name:         "To",
		Coordinate:   Coordinate{Longitude: 1, Latitude: 1},
		Source:       "test",
		HasFunctions: true,
		Functions:    FuncRoadTerminal,
	}
)

func TestCircuityEstimator_DefaultAppliesThirtyPercentCircuity(t *testing.T) {
	estimate, err := DefaultCircuityEstimator.Estimate(&RoadDistanceEstimateRequest{
		Sequence:               1,
		From:                   b6EstFrom,
		To:                     b6EstTo,
		StraightLineDistanceKm: 100,
	})
	if err != nil {
		t.Fatalf("Estimate failed: %v", err)
	}

	if DefaultCircuityEstimator.Factor != DefaultCircuityFactor {
		t.Fatalf("DefaultCircuityEstimator.Factor = %v, want %v", DefaultCircuityEstimator.Factor, DefaultCircuityFactor)
	}
	almostEqual(t, estimate.DistanceKm, 130.0, 1e-9, "default circuity distance")
	if estimate.Model != "circuity-1.3" {
		t.Fatalf("Model = %q, want %q", estimate.Model, "circuity-1.3")
	}
	if !strings.Contains(estimate.Warning, "great-circle distance") {
		t.Fatalf("Warning = %q, expected to contain %q", estimate.Warning, "great-circle distance")
	}
}

func TestCircuityEstimator_UsesSuppliedFactorAndNamesIt(t *testing.T) {
	cases := []struct {
		factor        float64
		expectedKm    float64
		expectedModel string
	}{
		{1.0, 100.0, "circuity-1"},
		{1.25, 125.0, "circuity-1.25"},
		{1.4567, 145.67, "circuity-1.457"},
	}

	for _, tc := range cases {
		t.Run(tc.expectedModel, func(t *testing.T) {
			est, err := NewCircuityRoadDistanceEstimator(tc.factor)
			if err != nil {
				t.Fatalf("NewCircuityRoadDistanceEstimator(%v) failed: %v", tc.factor, err)
			}
			estimate, err := est.Estimate(&RoadDistanceEstimateRequest{
				Sequence:               1,
				From:                   b6EstFrom,
				To:                     b6EstTo,
				StraightLineDistanceKm: 100,
			})
			if err != nil {
				t.Fatalf("Estimate failed: %v", err)
			}

			almostEqual(t, estimate.DistanceKm, tc.expectedKm, 1e-9, "circuity distance")
			if estimate.Model != tc.expectedModel {
				t.Fatalf("Model = %q, want %q", estimate.Model, tc.expectedModel)
			}
		})
	}
}

func TestCircuityEstimator_RejectsFactorBelowOneOrNotFinite(t *testing.T) {
	factors := []float64{
		0.99,
		0.0,
		-1.3,
		math.NaN(),
		math.Inf(1),
	}

	for _, factor := range factors {
		t.Run(fmt.Sprintf("%v", factor), func(t *testing.T) {
			_, err := NewCircuityRoadDistanceEstimator(factor)
			assertErrIs(t, err, ErrOutOfRange, "circuity factor must be finite and at least 1")
		})
	}
}

func TestRoadDistanceEstimators_RejectInvalidStraightLineDistance(t *testing.T) {
	distances := []float64{
		-1.0,
		math.NaN(),
		math.Inf(1),
	}

	for _, straightLineKm := range distances {
		t.Run(fmt.Sprintf("%v", straightLineKm), func(t *testing.T) {
			req := &RoadDistanceEstimateRequest{
				Sequence:               1,
				From:                   b6EstFrom,
				To:                     b6EstTo,
				StraightLineDistanceKm: straightLineKm,
			}

			_, err := DefaultCircuityEstimator.Estimate(req)
			assertErrIs(t, err, ErrOutOfRange, "Straight-line distance")

			_, err = DefaultDistanceDecayEstimator.Estimate(req)
			assertErrIs(t, err, ErrOutOfRange, "Straight-line distance")
		})
	}
}

func TestRoadDistanceEstimators_RejectNullRequest(t *testing.T) {
	_, err := DefaultCircuityEstimator.Estimate(nil)
	assertErrIs(t, err, ErrInvalidArgument, "")

	_, err = DefaultDistanceDecayEstimator.Estimate(nil)
	assertErrIs(t, err, ErrInvalidArgument, "")
}

func TestRoadDistanceEstimators_ReturnZeroForZeroStraightLineDistance(t *testing.T) {
	req := &RoadDistanceEstimateRequest{
		Sequence:               1,
		From:                   b6EstFrom,
		To:                     b6EstFrom,
		StraightLineDistanceKm: 0.0,
	}

	circuity, err := DefaultCircuityEstimator.Estimate(req)
	if err != nil {
		t.Fatalf("DefaultCircuityEstimator.Estimate failed: %v", err)
	}
	if circuity.DistanceKm != 0.0 {
		t.Fatalf("DefaultCircuityEstimator DistanceKm = %v, want 0", circuity.DistanceKm)
	}

	decay, err := DefaultDistanceDecayEstimator.Estimate(req)
	if err != nil {
		t.Fatalf("DefaultDistanceDecayEstimator.Estimate failed: %v", err)
	}
	if decay.DistanceKm != 0.0 {
		t.Fatalf("DefaultDistanceDecayEstimator DistanceKm = %v, want 0", decay.DistanceKm)
	}
}

func TestMovement_UsesConfiguredCircuityEstimatorForRoadLegs(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	est, err := NewCircuityRoadDistanceEstimator(1.25)
	if err != nil {
		t.Fatalf("NewCircuityRoadDistanceEstimator failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.RoadDistanceEstimator = est

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	road := res.Legs[0]

	if road.Feature.Properties.StraightLineLength == nil {
		t.Fatalf("expected non-nil StraightLineLength")
	}
	almostEqual(t, road.Length(), *road.Feature.Properties.StraightLineLength*1.25, 1e-9, "road length")
	if road.Feature.Properties.DistanceBasis == nil || *road.Feature.Properties.DistanceBasis != "circuity_estimate" {
		t.Fatalf("DistanceBasis = %v, want %q", road.Feature.Properties.DistanceBasis, "circuity_estimate")
	}
	if road.Feature.Properties.DistanceSource == nil || *road.Feature.Properties.DistanceSource != "circuity-1.25" {
		t.Fatalf("DistanceSource = %v, want %q", road.Feature.Properties.DistanceSource, "circuity-1.25")
	}
	if road.Feature.Properties.DistanceWarning == nil || !strings.Contains(*road.Feature.Properties.DistanceWarning, "great-circle distance") {
		t.Fatalf("DistanceWarning = %v, expected to contain %q", road.Feature.Properties.DistanceWarning, "great-circle distance")
	}
	almostEqual(t, road.DurationHours(), road.Length()/60.0, 1e-9, "road duration hours")
}
