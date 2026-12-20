package traderouter

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"testing"
)

var b1ManausWarningRegex = regexp.MustCompile(
	`^BRMAO is .+ km from the nearest node of the maritime network, beyond the 50 km NetworkAccessWarningKm\. The route joins the network there in a straight line, counted in the length.*$`,
)

func TestMovement_WarnsWhenAPortLiesFarFromTheMaritimeNetwork(t *testing.T) {
	// Manaus, 1,500 km up the Amazon, which the network does not follow.
	res, err := CalculateMovementText("Port NLRTM to Port BRMAO Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]

	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "maritime_network" {
		t.Fatalf("DistanceBasis = %v, want \"maritime_network\"", leg.Feature.Properties.DistanceBasis)
	}
	if leg.Feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	warning := *leg.Feature.Properties.DistanceWarning
	if !b1ManausWarningRegex.MatchString(warning) {
		t.Fatalf("DistanceWarning = %q, did not match expected pattern", warning)
	}
	if strings.Contains(warning, "NLRTM") {
		t.Fatalf("DistanceWarning should not contain NLRTM: %q", warning)
	}
}

func TestMovement_NamesBothEndsWhenBothLieFarFromTheNetwork(t *testing.T) {
	res, err := CalculateMovementText("Port BRMAO to Port CUMOA Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]

	if leg.Feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	warning := *leg.Feature.Properties.DistanceWarning
	if !strings.HasPrefix(warning, "BRMAO is ") || !strings.Contains(warning, " and CUMOA is ") {
		t.Fatalf("unexpected DistanceWarning: %q", warning)
	}
}

func TestMovement_DoesNotWarnBetweenWellConnectedPorts(t *testing.T) {
	res, err := CalculateMovementText("Port NLRTM to Port SGSIN Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	if res.Legs[0].Feature.Properties.DistanceWarning != nil {
		t.Fatalf("expected nil DistanceWarning, got %q", *res.Legs[0].Feature.Properties.DistanceWarning)
	}
}

func TestMovement_ThresholdFollowsTheSeaOptions(t *testing.T) {
	// Moa, Cuba, lies about 73 km from the nearest node.
	defaultRes, err := CalculateMovementText("Port NLRTM to Port CUMOA Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}
	if len(defaultRes.Legs) != 1 || defaultRes.Legs[0].Feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected DistanceWarning for CUMOA with default threshold")
	}
	if !strings.Contains(*defaultRes.Legs[0].Feature.Properties.DistanceWarning, "CUMOA is 7") {
		t.Fatalf("expected warning containing \"CUMOA is 7\", got %q", *defaultRes.Legs[0].Feature.Properties.DistanceWarning)
	}

	legs, err := ParseMovement("Port NLRTM to Port CUMOA Sea")
	if err != nil {
		t.Fatalf("ParseMovement error: %v", err)
	}
	seaOpts := NewOptions()
	seaOpts.NetworkAccessWarningKm = 100.0
	request := NewMovementRequest(legs...)
	request.SeaOptions = seaOpts

	raisedRes, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement error: %v", err)
	}
	if len(raisedRes.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(raisedRes.Legs))
	}
	if raisedRes.Legs[0].Feature.Properties.DistanceWarning != nil {
		t.Fatalf("expected nil DistanceWarning with 100 km threshold, got %q", *raisedRes.Legs[0].Feature.Properties.DistanceWarning)
	}
}

func TestRoute_InfiniteThresholdTurnsTheWarningOff(t *testing.T) {
	manaus := Coordinate{Longitude: -60.0086, Latitude: -3.144}
	rotterdam := Coordinate{Longitude: 4.0, Latitude: 51.95}

	opts := NewOptions()
	opts.NetworkAccessWarningKm = math.Inf(1)
	feature, err := Calculate(manaus, rotterdam, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if feature.Properties.DistanceWarning != nil {
		t.Fatalf("expected nil DistanceWarning with +Inf threshold, got %q", *feature.Properties.DistanceWarning)
	}
}

func TestRoute_SaysTheLengthLeavesTheGapOutWithoutAppendedEnds(t *testing.T) {
	manaus := Coordinate{Longitude: -60.0086, Latitude: -3.144}
	rotterdam := Coordinate{Longitude: 4.0, Latitude: 51.95}

	feature, err := Calculate(manaus, rotterdam, nil)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	warning := *feature.Properties.DistanceWarning
	const wantSuffix = "The route does not run to the requested point, so its length leaves part or all of the gap out."
	if !strings.HasPrefix(warning, "The origin is ") || !strings.HasSuffix(warning, wantSuffix) {
		t.Fatalf("unexpected DistanceWarning: %q", warning)
	}
}

func TestRoute_CapitalisesTheDestinationWhenOnlyItLiesFar(t *testing.T) {
	rotterdam := Coordinate{Longitude: 4.0, Latitude: 51.95}
	manaus := Coordinate{Longitude: -60.0086, Latitude: -3.144}

	feature, err := Calculate(rotterdam, manaus, nil)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if feature.Properties.DistanceWarning == nil || !strings.HasPrefix(*feature.Properties.DistanceWarning, "The destination is ") {
		t.Fatalf("unexpected DistanceWarning: %v", feature.Properties.DistanceWarning)
	}
}

func TestRoute_MeasuresFromTheRequestedPointWhenPortsAreIncluded(t *testing.T) {
	manaus := Coordinate{Longitude: -60.0086, Latitude: -3.144}
	rotterdam := Coordinate{Longitude: 4.0, Latitude: 51.95}

	opts := NewOptions()
	opts.IncludePorts = true
	feature, err := Calculate(manaus, rotterdam, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	warning := *feature.Properties.DistanceWarning
	if !strings.HasPrefix(warning, "The origin is ") || strings.Contains(warning, "the destination") {
		t.Fatalf("unexpected DistanceWarning: %q", warning)
	}
}

func TestRoute_SaysAStraightLineWhenBothEndsSnapToOneNode(t *testing.T) {
	// Two points a few kilometres apart in central Australia share the same nearest node, far inland.
	first := Coordinate{Longitude: 133.88, Latitude: -23.70}
	second := Coordinate{Longitude: 133.92, Latitude: -23.70}

	feature, err := Calculate(first, second, nil)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if feature.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	warning := *feature.Properties.DistanceWarning
	const wantSuffix = "Both ends snap to the same node, so the route is a straight line between them, which may cross land and is not a sailed track."
	if !strings.HasPrefix(warning, "The origin is ") ||
		!strings.Contains(warning, " and the destination is ") ||
		!strings.HasSuffix(warning, wantSuffix) {
		t.Fatalf("unexpected DistanceWarning: %q", warning)
	}
}

func TestRoute_WarningReadsTheSameInEveryCulture(t *testing.T) {
	// Go's number formatting in formatNumberCommas is always locale-invariant (uses ',' as thousands separator).
	manaus := Coordinate{Longitude: -60.0086, Latitude: -3.144}
	rotterdam := Coordinate{Longitude: 4.0, Latitude: 51.95}

	first, err := Calculate(manaus, rotterdam, nil)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	second, err := Calculate(manaus, rotterdam, nil)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if first.Properties.DistanceWarning == nil || second.Properties.DistanceWarning == nil {
		t.Fatalf("expected non-nil DistanceWarning")
	}
	if *second.Properties.DistanceWarning != *first.Properties.DistanceWarning {
		t.Fatalf("DistanceWarning differed across calls: %q vs %q", *second.Properties.DistanceWarning, *first.Properties.DistanceWarning)
	}
	if !strings.Contains(*second.Properties.DistanceWarning, ",") {
		t.Fatalf("expected invariant thousands separator ',' in %q", *second.Properties.DistanceWarning)
	}
}

func TestRoute_WarningIsSerialisedAndTheMeasurementsAreNot(t *testing.T) {
	res, err := CalculateMovementText("Port NLRTM to Port BRMAO Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}

	data, err := json.Marshal(res.Legs[0].Feature.Properties)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}
	rawJSON := string(data)
	if !strings.Contains(rawJSON, `"distance_warning"`) {
		t.Fatalf("expected \"distance_warning\" in %s", rawJSON)
	}
	if strings.Contains(rawJSON, "NetworkAccessKm") || strings.Contains(rawJSON, "network_access") {
		t.Fatalf("internal network access measurements must not be serialized: %s", rawJSON)
	}
}

func TestOptions_RejectANegativeOrUndefinedThreshold(t *testing.T) {
	cases := []struct {
		name  string
		value float64
	}{
		{"negative", -1.0},
		{"nan", math.NaN()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := NewOptions()
			opts.NetworkAccessWarningKm = tc.value
			err := opts.Validate()
			assertErrIs(t, err, ErrOutOfRange, "")
			var ce *codedError
			if !errors.As(err, &ce) || ce.Param() != "NetworkAccessWarningKm" {
				t.Fatalf("expected parameter name NetworkAccessWarningKm, got %v", err)
			}
		})
	}
}

func TestOptions_CloneKeepsTheThreshold(t *testing.T) {
	opts := NewOptions()
	opts.NetworkAccessWarningKm = 80.0
	cloned, err := opts.Clone()
	if err != nil {
		t.Fatalf("Clone error: %v", err)
	}
	if cloned.NetworkAccessWarningKm != 80.0 {
		t.Fatalf("cloned.NetworkAccessWarningKm = %v, want 80.0", cloned.NetworkAccessWarningKm)
	}
}
