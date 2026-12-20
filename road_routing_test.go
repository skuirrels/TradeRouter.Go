package traderouter

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func b6CreateDirectProviderRequest() RoadRouteRequest {
	return RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{Longitude: 0, Latitude: 0}, Source: "test"},
		To:       ResolvedLocation{Coordinate: Coordinate{Longitude: 1, Latitude: 1}, Source: "test"},
	}
}

func b6CreateProviderRequest(t *testing.T, provider RoadRouteProvider, mode RoadRoutingMode) *MovementRequest {
	t.Helper()
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatal(err)
	}
	req := NewMovementRequest(legs...)
	req.RoadRouteProvider = provider
	req.RoadRoutingMode = mode
	return req
}

type b6StubRoadProvider struct {
	result   *RoadRouteResult
	requests []RoadRouteRequest
}

func (p *b6StubRoadProvider) Route(_ context.Context, req RoadRouteRequest) (*RoadRouteResult, error) {
	p.requests = append(p.requests, req)
	return p.result, nil
}

func b6StubHTTPClient(body string, status int, captured **url.URL) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if captured != nil {
				*captured = req.URL
			}
			return mockHTTPResponse(status, body), nil
		}),
	}
}

func TestRoadRouting_MovementRoadFallbackUsesLabelledDistanceDecayEstimate(t *testing.T) {
	res, err := CalculateMovementText("Pickup GBLGW to Airport GBLHR Road", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	road := res.Legs[0]
	props := road.Feature.Properties
	if props.DistanceBasis == nil || *props.DistanceBasis != "circuity_estimate" {
		t.Fatalf("DistanceBasis = %v", props.DistanceBasis)
	}
	if props.DistanceSource == nil || *props.DistanceSource != "distance-decay-1.6174x^0.95797" {
		t.Fatalf("DistanceSource = %v", props.DistanceSource)
	}
	if props.GeometryBasis == nil || *props.GeometryBasis != "great_circle" {
		t.Fatalf("GeometryBasis = %v", props.GeometryBasis)
	}
	if props.DistanceWarning == nil || !strings.Contains(*props.DistanceWarning, "no road-network route") {
		t.Fatalf("DistanceWarning = %v", props.DistanceWarning)
	}
	if props.StraightLineLength == nil || *props.StraightLineLength < 39.0 || *props.StraightLineLength > 41.0 {
		t.Fatalf("StraightLineLength = %v", props.StraightLineLength)
	}
	wantLen := DefaultDistanceDecayCoefficient * math.Pow(*props.StraightLineLength, DefaultDistanceDecayExponent)
	almostEqual(t, road.Length(), wantLen, 1e-6, "road length")
	almostEqual(t, road.DurationHours(), road.Length()/60.0, 1e-6, "road duration")
}

func TestRoadRouting_DistanceDecayEstimateAppliesMoreCircuityToShorterJourneys(t *testing.T) {
	from := ResolvedLocation{Code: "FROM", Name: "From", Coordinate: Coordinate{0, 0}, Source: "test", Functions: FuncRoadTerminal}
	to := ResolvedLocation{Code: "TO", Name: "To", Coordinate: Coordinate{1, 1}, Source: "test", Functions: FuncRoadTerminal}
	est := DefaultDistanceDecayEstimator

	e10, err := est.Estimate(&RoadDistanceEstimateRequest{Sequence: 1, From: from, To: to, StraightLineDistanceKm: 10})
	if err != nil {
		t.Fatal(err)
	}
	e100, err := est.Estimate(&RoadDistanceEstimateRequest{Sequence: 1, From: from, To: to, StraightLineDistanceKm: 100})
	if err != nil {
		t.Fatal(err)
	}
	e1000, err := est.Estimate(&RoadDistanceEstimateRequest{Sequence: 1, From: from, To: to, StraightLineDistanceKm: 1000})
	if err != nil {
		t.Fatal(err)
	}
	shortRatio := e10.DistanceKm / 10
	mediumRatio := e100.DistanceKm / 100
	longRatio := e1000.DistanceKm / 1000
	if !(shortRatio > mediumRatio && mediumRatio > longRatio && longRatio >= 1.0) {
		t.Fatalf("unexpected ratios: short=%f medium=%f long=%f", shortRatio, mediumRatio, longRatio)
	}
}

func TestRoadRouting_DistanceDecayEstimateCanBeOverriddenWithoutChangingDefault(t *testing.T) {
	est, err := NewDistanceDecayRoadDistanceEstimator(1.4, 0.95)
	if err != nil {
		t.Fatal(err)
	}
	from := ResolvedLocation{Code: "FROM", Name: "From", Coordinate: Coordinate{0, 0}, Source: "test", Functions: FuncRoadTerminal}
	to := ResolvedLocation{Code: "TO", Name: "To", Coordinate: Coordinate{1, 1}, Source: "test", Functions: FuncRoadTerminal}
	out, err := est.Estimate(&RoadDistanceEstimateRequest{Sequence: 1, From: from, To: to, StraightLineDistanceKm: 100})
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, out.DistanceKm, 1.4*math.Pow(100, 0.95), 1e-9, "distance")
	if out.Model != "distance-decay-1.4x^0.95" {
		t.Fatalf("model = %q", out.Model)
	}
	if DefaultDistanceDecayEstimator.Coefficient != DefaultDistanceDecayCoefficient {
		t.Fatalf("default coefficient mutated")
	}
}

func TestRoadRouting_DistanceDecayEstimateRejectsInvalidParameters(t *testing.T) {
	cases := []struct {
		name  string
		coeff float64
		exp   float64
	}{
		{"coeff_low", 0.9, 0.95},
		{"coeff_nan", math.NaN(), 0.95},
		{"exp_zero", 1.4, 0.0},
		{"exp_gt_one", 1.4, 1.1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewDistanceDecayRoadDistanceEstimator(tc.coeff, tc.exp)
			assertErrIs(t, err, ErrOutOfRange, "")
		})
	}
}

func TestRoadRouting_MovementSuppliedRouteOverridesEstimateAndDrivesEmissions(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatal(err)
	}
	req := NewMovementRequest(legs...)
	req.CargoTonnes = f64Ptr(20.0)
	req.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 64.0, Source: "known-route"}

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatal(err)
	}
	road := res.Legs[0]
	almostEqual(t, road.Length(), 64.0, 1e-9, "length")
	almostEqual(t, road.DurationHours(), 64.0/60.0, 1e-9, "duration")
	almostEqual(t, road.Co2eKgPerTonne(), 8.0, 1e-9, "co2e per tonne")
	almostEqual(t, *road.Co2eKg(), 160.0, 1e-9, "co2e kg")
	if *road.Feature.Properties.DistanceBasis != "supplied" || *road.Feature.Properties.DistanceSource != "known-route" {
		t.Fatalf("unexpected basis/source: %v/%v", road.Feature.Properties.DistanceBasis, road.Feature.Properties.DistanceSource)
	}
	if road.Feature.Properties.DistanceWarning != nil {
		t.Fatalf("expected nil warning, got %q", *road.Feature.Properties.DistanceWarning)
	}
}

func TestRoadRouting_MovementContextUsesProviderDistanceAndConfiguredSpeedByDefault(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(64.0),
			DurationHours: f64Ptr(0.9),
			Geometry: []Coordinate{
				{-0.19028, 51.14806},
				{-0.25, 51.25},
				{-0.45, 51.46667},
			},
			Source:      "osrm",
			Profile:     "driving",
			DataVersion: "planet-2026-09",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	road := res.Legs[0]
	if len(provider.requests) != 1 {
		t.Fatalf("expected 1 provider request, got %d", len(provider.requests))
	}
	almostEqual(t, road.Length(), 64.0, 1e-9, "length")
	almostEqual(t, road.DurationHours(), 64.0/60.0, 1e-9, "duration")
	if len(road.Feature.Geometry.Positions()) != 3 {
		t.Fatalf("expected 3 coords, got %d", len(road.Feature.Geometry.Positions()))
	}
	props := road.Feature.Properties
	if *props.DistanceBasis != "road_network" || *props.DistanceSource != "osrm" ||
		*props.RoutingProfile != "driving" || *props.RoutingDataVersion != "planet-2026-09" ||
		*props.DurationBasis != "assumed_speed" || *props.GeometryBasis != "road_network" {
		t.Fatalf("unexpected props: %+v", props)
	}
}

func TestRoadRouting_MovementContextCanOptIntoProviderDurationWithoutConfiguredRoadSpeed(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(64.0),
			DurationHours: f64Ptr(0.9),
			Source:        "stub",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	req.RoadDurationMode = RoadDurationRouteDurationWhenAvailable
	delete(req.SpeedsKmh, ModeRoad)

	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	road := res.Legs[0]
	almostEqual(t, road.DurationHours(), 0.9, 1e-9, "duration")
	if *road.Feature.Properties.DurationBasis != "provider" {
		t.Fatalf("DurationBasis = %v", *road.Feature.Properties.DurationBasis)
	}
}

func TestRoadRouting_MovementContextConfiguredRoadSpeedAppliesToProviderDistance(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(64.0),
			DurationHours: f64Ptr(0.9),
			Source:        "stub",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	req.SpeedsKmh[ModeRoad] = 80.0

	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	road := res.Legs[0]
	almostEqual(t, road.DurationHours(), 64.0/80.0, 1e-9, "duration")
	if *road.Feature.Properties.DurationBasis != "assumed_speed" {
		t.Fatalf("DurationBasis = %v", *road.Feature.Properties.DurationBasis)
	}
}

func TestRoadRouting_MovementContextProviderDurationOptInFallsBackToConfiguredSpeedWhenMissing(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:     RoadRouteSuccess,
			DistanceKm: f64Ptr(64.0),
			Source:     "stub",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	req.RoadDurationMode = RoadDurationRouteDurationWhenAvailable

	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	road := res.Legs[0]
	almostEqual(t, road.DurationHours(), 64.0/60.0, 1e-9, "duration")
	if *road.Feature.Properties.DurationBasis != "assumed_speed" {
		t.Fatalf("DurationBasis = %v", *road.Feature.Properties.DurationBasis)
	}
}

func TestRoadRouting_MovementRejectsUnknownRoadDurationMode(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatal(err)
	}
	req := NewMovementRequest(legs...)
	req.RoadDurationMode = RoadDurationMode(999)
	_, err = DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrInvalidArgument, "road-duration mode is unknown")
}

func TestRoadRouting_MovementContextCoverageOrAvailabilityFallsBackWithWarning(t *testing.T) {
	for _, status := range []RoadRouteStatus{RoadRouteOutsideCoverage, RoadRouteUnavailable} {
		t.Run(status.String(), func(t *testing.T) {
			provider := &b6StubRoadProvider{
				result: &RoadRouteResult{
					Status:  status,
					Source:  "osrm",
					Message: "provider detail",
				},
			}
			req := b6CreateProviderRequest(t, provider, RoadRoutingPreferNetworkThenEstimate)
			res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			road := res.Legs[0]
			if *road.Feature.Properties.DistanceBasis != "circuity_estimate" {
				t.Fatalf("DistanceBasis = %v", *road.Feature.Properties.DistanceBasis)
			}
			wantPrefix := "osrm returned " + status.String() + ": provider detail."
			if road.Feature.Properties.DistanceWarning == nil || !strings.HasPrefix(*road.Feature.Properties.DistanceWarning, wantPrefix) {
				t.Fatalf("warning = %v, want prefix %q", road.Feature.Properties.DistanceWarning, wantPrefix)
			}
		})
	}
}

func TestRoadRouting_MovementContextNoRouteDoesNotSilentlyEstimate(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:  RoadRouteNoRoute,
			Source:  "osrm",
			Message: "disconnected network",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingPreferNetworkThenEstimate)
	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	assertErrIs(t, err, ErrInvalidOperation, "has no route")
	assertErrIs(t, err, ErrInvalidOperation, "disconnected network")
}

func TestRoadRouting_MovementSyncRejectsProviderIO(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{Status: RoadRouteUnavailable, Source: "stub"},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingPreferNetworkThenEstimate)
	_, err := DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrInvalidOperation, "CalculateMovementContext")
}

func TestRoadRouting_MovementSyncSuppliedRoadRouteTakesPrecedenceWithoutCallingProvider(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{Status: RoadRouteSuccess, DistanceKm: f64Ptr(70.0), Source: "stub"},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingPreferNetworkThenEstimate)
	req.RoadRouteOverrides[1] = &SuppliedRoute{DistanceKm: 64.0, Source: "known-route"}

	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected 0 provider calls, got %d", len(provider.requests))
	}
	if res.Legs[0].Length() != 64.0 || *res.Legs[0].Feature.Properties.DistanceBasis != "supplied" {
		t.Fatalf("unexpected leg: len=%f basis=%v", res.Legs[0].Length(), res.Legs[0].Feature.Properties.DistanceBasis)
	}
}

func TestRoadRouting_MovementContextRequireNetworkRejectsMissingProvider(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatal(err)
	}
	req := NewMovementRequest(legs...)
	req.RoadRoutingMode = RoadRoutingRequireNetwork
	_, err = DefaultEngine().CalculateMovementContext(context.Background(), req)
	assertErrIs(t, err, ErrInvalidOperation, "requires a road-network provider")
}

func TestRoadRouting_MovementSyncEstimateOnlyDoesNotCallConfiguredProvider(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{Status: RoadRouteSuccess, DistanceKm: f64Ptr(64.0), Source: "stub"},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingEstimateOnly)
	res, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected 0 provider calls, got %d", len(provider.requests))
	}
	if *res.Legs[0].Feature.Properties.DistanceBasis != "circuity_estimate" {
		t.Fatalf("DistanceBasis = %v", *res.Legs[0].Feature.Properties.DistanceBasis)
	}
}

func TestRoadRouting_MovementContextObservesCancellationWithoutCallingProvider(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road")
	if err != nil {
		t.Fatal(err)
	}
	req := NewMovementRequest(legs...)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = DefaultEngine().CalculateMovementContext(ctx, req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestRoadRouting_MovementContextProviderGeometryAlwaysRetainsExactMovementEndpoints(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(64.0),
			DurationHours: f64Ptr(1.0),
			Geometry: []Coordinate{
				{-0.190279, 51.14806},
				{-0.25, 51.25},
				{-0.450001, 51.46667},
			},
			Source: "stub",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	coords := res.Legs[0].Feature.Geometry.Positions()
	if len(coords) != 5 {
		t.Fatalf("expected 5 coords, got %d", len(coords))
	}
	almostEqual(t, coords[0][0], -0.19028, 1e-12, "start lon")
	if coords[0][1] != 51.14806 {
		t.Fatalf("start lat = %v", coords[0][1])
	}
	almostEqual(t, coords[len(coords)-1][0], -0.45, 1e-12, "end lon")
	if coords[len(coords)-1][1] != 51.46667 {
		t.Fatalf("end lat = %v", coords[len(coords)-1][1])
	}
}

func TestRoadRouting_MovementContextZeroLengthProviderGeometryRemainsValidLineString(t *testing.T) {
	coord := Coordinate{Longitude: -0.45, Latitude: 51.46667}
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(0.0),
			DurationHours: f64Ptr(0.0),
			Geometry:      []Coordinate{coord, coord, coord},
			Source:        "stub",
		},
	}
	req := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(coord, ""),
		To:   LocationFromCoordinate(coord, ""),
		Mode: ModeRoad,
	})
	req.RoadRouteProvider = provider
	req.RoadRoutingMode = RoadRoutingRequireNetwork

	res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	geom := res.Legs[0].Feature.Geometry
	if geom.Type() != "LineString" {
		t.Fatalf("geom type = %q", geom.Type())
	}
	coords := geom.Positions()
	if len(coords) != 2 || coords[0] != coords[1] {
		t.Fatalf("unexpected zero-length coords: %v", coords)
	}
}

func TestRoadRouting_MovementContextRejectsBlankProviderSourceForFailureResult(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{Status: RoadRouteUnavailable, Source: " "},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingPreferNetworkThenEstimate)
	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	assertErrIs(t, err, ErrInvalidOperation, "blank source")
}

func TestRoadRouting_MovementContextRejectsZeroProviderDurationForNonZeroDistance(t *testing.T) {
	provider := &b6StubRoadProvider{
		result: &RoadRouteResult{
			Status:        RoadRouteSuccess,
			DistanceKm:    f64Ptr(64.0),
			DurationHours: f64Ptr(0.0),
			Source:        "stub",
		},
	}
	req := b6CreateProviderRequest(t, provider, RoadRoutingRequireNetwork)
	_, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	assertErrIs(t, err, ErrInvalidOperation, "non-positive duration")
}

func TestRoadRouting_OsrmProviderParsesDistanceDurationGeometryAndBuildsInvariantRequest(t *testing.T) {
	const body = `{
  "code": "Ok",
  "routes": [{
    "distance": 64321.0,
    "duration": 3600.0,
    "geometry": {
      "type": "LineString",
      "coordinates": [[-0.19028, 51.14806], [-0.45, 51.46667]]
    }
  }]
}`
	var reqURL *url.URL
	provider, err := NewOSRMRoadRouteProvider(b6StubHTTPClient(body, http.StatusOK, &reqURL), "http://127.0.0.1:5000", "driving", "planet-test", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	res, err := provider.Route(context.Background(), RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Code: "GBLGW", Name: "Gatwick", Coordinate: Coordinate{-0.19028, 51.14806}, Source: "test"},
		To:       ResolvedLocation{Code: "GBLHR", Name: "Heathrow", Coordinate: Coordinate{-0.45, 51.46667}, Source: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != RoadRouteSuccess || *res.DistanceKm != 64.321 || *res.DurationHours != 1.0 || len(res.Geometry) != 2 || res.DataVersion != "planet-test" {
		t.Fatalf("unexpected result: %+v", res)
	}
	wantSub := "/route/v1/driving/-0.19028,51.14806;-0.45,51.46667?overview=full&geometries=geojson&steps=false&radiuses=10000;10000"
	if reqURL == nil || !strings.Contains(reqURL.String(), wantSub) {
		t.Fatalf("reqURL = %v, want substring %q", reqURL, wantSub)
	}
}

func TestRoadRouting_OsrmProviderMapsNoSegmentToOutsideCoverage(t *testing.T) {
	provider, err := NewOSRMRoadRouteProvider(
		b6StubHTTPClient(`{"code":"NoSegment","message":"Could not find a matching segment"}`, http.StatusBadRequest, nil),
		"http://127.0.0.1:5000", "driving", "", 10_000,
	)
	if err != nil {
		t.Fatal(err)
	}
	res, err := provider.Route(context.Background(), b6CreateDirectProviderRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != RoadRouteOutsideCoverage || !strings.Contains(res.Message, "matching segment") {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRoadRouting_OsrmProviderMissingRouteSummaryValueIsUnavailable(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{"missing_distance", `{"code":"Ok","routes":[{"duration":120}]}`},
		{"missing_duration", `{"code":"Ok","routes":[{"distance":1000}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := NewOSRMRoadRouteProvider(b6StubHTTPClient(tc.json, http.StatusOK, nil), "http://127.0.0.1:5000", "driving", "", 10_000)
			if err != nil {
				t.Fatal(err)
			}
			res, err := provider.Route(context.Background(), b6CreateDirectProviderRequest())
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != RoadRouteUnavailable || !strings.Contains(res.Message, "no usable route summary") {
				t.Fatalf("unexpected result: %+v", res)
			}
		})
	}
}

func TestRoadRouting_OsrmProviderNormalizesLongitudesForHttpApi(t *testing.T) {
	var reqURL *url.URL
	provider, err := NewOSRMRoadRouteProvider(b6StubHTTPClient(`{"code":"NoSegment"}`, http.StatusBadRequest, &reqURL), "http://127.0.0.1:5000", "driving", "", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Route(context.Background(), RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{190, 1}, Source: "test"},
		To:       ResolvedLocation{Coordinate: Coordinate{-190, 2}, Source: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if reqURL == nil || !strings.Contains(reqURL.Path, "/-170,1;170,2") {
		t.Fatalf("unexpected path: %v", reqURL)
	}
}

func TestRoadRouting_OsrmProviderRejectsNonHttpBaseUri(t *testing.T) {
	_, err := NewOSRMRoadRouteProvider(&http.Client{}, "file:///tmp/osrm", "driving", "", 10_000)
	assertErrIs(t, err, ErrInvalidArgument, "HTTP or HTTPS")
}

func TestRoadRouting_SeaRouteReportsNetworkDistanceProvenance(t *testing.T) {
	route, err := CalculateByCode("FRMRS", "ZACPT", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := route.Properties
	if *p.DistanceBasis != "maritime_network" || *p.DistanceSource != "marnet" ||
		*p.DurationBasis != "assumed_speed" || *p.GeometryBasis != "maritime_network" {
		t.Fatalf("unexpected provenance: %+v", p)
	}
}

func TestRoadRouting_SeaRouteCustomGraphDoesNotClaimMarnetProvenance(t *testing.T) {
	g := NewMaritimeGraph()
	if err := g.AddEdge(Coordinate{0, 0}, Coordinate{1, 0}, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := g.BuildIndex(); err != nil {
		t.Fatal(err)
	}
	ports, err := NewPortDatabase(nil)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := NewEngine(g, ports)
	if err != nil {
		t.Fatal(err)
	}
	route, err := eng.CalculateRoute(Coordinate{0, 0}, Coordinate{1, 0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if *route.Properties.DistanceBasis != "maritime_network" || *route.Properties.DistanceSource != "custom_graph" {
		t.Fatalf("unexpected provenance: %v / %v", route.Properties.DistanceBasis, route.Properties.DistanceSource)
	}
}
