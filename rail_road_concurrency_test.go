package traderouter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRailRoutingNorthAmericaAndFallback(t *testing.T) {
	la := Coordinate{-118.2437, 34.0522}
	chi := Coordinate{-87.6298, 41.8781}
	req := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(la, "Los Angeles"),
		To:   LocationFromCoordinate(chi, "Chicago"),
		Mode: ModeRail,
	})
	res, err := CalculateMovement(req)
	if err != nil {
		t.Fatal(err)
	}
	leg := res.Legs[0]
	if *leg.Feature.Properties.DistanceBasis != "rail_network" || *leg.Feature.Properties.DistanceSource != "narn" {
		t.Fatalf("expected narn rail_network, got %s/%s", *leg.Feature.Properties.DistanceBasis, *leg.Feature.Properties.DistanceSource)
	}
	if leg.Length() < 3300 || leg.Length() > 3800 {
		t.Fatalf("LA->Chicago rail length out of range: %.1f", leg.Length())
	}
	if !slices.Contains(*leg.Feature.Properties.Railroads, "BNSF") && !slices.Contains(*leg.Feature.Properties.Railroads, "UP") {
		t.Fatalf("expected BNSF or UP in %v", *leg.Feature.Properties.Railroads)
	}
	if leg.Co2eGramsPerTonneKm() != 16.1 {
		t.Fatalf("expected NA rail factor 16.1, got %v", leg.Co2eGramsPerTonneKm())
	}

	// GreatCircleOnly still uses NA factor 16.1
	gcReq := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(la, "Los Angeles"),
		To:   LocationFromCoordinate(chi, "Chicago"),
		Mode: ModeRail,
	})
	gcReq.RailRoutingMode = RailRoutingGreatCircleOnly
	gcRes, err := CalculateMovement(gcReq)
	if err != nil {
		t.Fatal(err)
	}
	if *gcRes.Legs[0].Feature.Properties.DistanceBasis != "great_circle" || gcRes.Legs[0].Co2eGramsPerTonneKm() != 16.1 {
		t.Fatalf("GreatCircleOnly NA rail mismatch: basis=%s co2=%.1f", *gcRes.Legs[0].Feature.Properties.DistanceBasis, gcRes.Legs[0].Co2eGramsPerTonneKm())
	}

	// European rail leg uses outside-NA warning and 30.7 factor
	euRes, err := CalculateMovementText("DEDUI to NLRTM Rail", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	euLeg := euRes.Legs[0]
	if euLeg.Co2eGramsPerTonneKm() != 30.7 {
		t.Fatalf("expected EU rail factor 30.7, got %v", euLeg.Co2eGramsPerTonneKm())
	}
	if euLeg.Feature.Properties.DistanceWarning == nil || !strings.HasPrefix(*euLeg.Feature.Properties.DistanceWarning, "DEDUI to NLRTM is outside the United States, Canada and Mexico") {
		t.Fatalf("unexpected EU rail warning: %v", euLeg.Feature.Properties.DistanceWarning)
	}

	// Rail interchange count & border crossing on CAMTR -> USDET
	caLegs, _ := ParseMovement("Station CAMTR to Station USDET Rail")
	caReq := NewMovementRequest(caLegs...)
	caReq.RailOriginTerminalHours = 24
	caReq.RailDestinationTerminalHours = 12
	caReq.RailBorderCrossingHours = 6
	caRes, err := CalculateMovement(caReq)
	if err != nil {
		t.Fatal(err)
	}
	caLeg := caRes.Legs[0]
	if *caLeg.Feature.Properties.BorderCrossings != 1 || caLeg.BorderHours() != 6 || caLeg.RailTerminalHours() != 36 {
		t.Fatalf("unexpected CAMTR->USDET allowances: bc=%v bh=%v th=%v",
			*caLeg.Feature.Properties.BorderCrossings, caLeg.BorderHours(), caLeg.RailTerminalHours())
	}

	// Negative snap distance rejected
	badSnap := NewMovementRequest(&MovementLeg{From: LocationFromCoordinate(la, "LA"), To: LocationFromCoordinate(chi, "CHI"), Mode: ModeRail})
	badSnap.RailNetworkSnapKm = -1.0
	if _, err := CalculateMovement(badSnap); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange, got %v", err)
	}

	// Explicit 0.0 snap distance is preserved (NOT overwritten with 25.0)
	zeroSnap := NewMovementRequest(&MovementLeg{From: LocationFromCoordinate(la, "LA"), To: LocationFromCoordinate(chi, "CHI"), Mode: ModeRail})
	zeroSnap.RailNetworkSnapKm = 0.0
	zsRes, err := CalculateMovement(zeroSnap)
	if err != nil || *zsRes.Legs[0].Feature.Properties.DistanceBasis != "great_circle" ||
		!strings.Contains(*zsRes.Legs[0].Feature.Properties.DistanceWarning, "beyond the 0 km limit") {
		t.Fatalf("zero snap failed: %+v err=%v", zsRes, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestOSRMRoadRouteProvider(t *testing.T) {
	req := RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{-0.19028, 51.14806}},
		To:       ResolvedLocation{Coordinate: Coordinate{-0.45, 51.46667}},
	}

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.String(), "/route/v1/driving/-0.19028,51.14806;-0.45,51.46667?overview=full&geometries=geojson&steps=false&radiuses=10000;10000") {
			t.Fatalf("unexpected OSRM URL: %s", r.URL.String())
		}
		return mockHTTPResponse(200, `{"code":"Ok","routes":[{"distance":64321,"duration":3600,"geometry":{"type":"LineString","coordinates":[[-0.19028,51.14806],[-0.45,51.46667]]}}]}`), nil
	})}
	p, err := NewOSRMRoadRouteProvider(client, "http://127.0.0.1:5000", "driving", "planet-test", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Route(context.Background(), req)
	if err != nil || res.Status != RoadRouteSuccess || *res.DistanceKm != 64.321 || *res.DurationHours != 1.0 || res.DataVersion != "planet-test" {
		t.Fatalf("unexpected OSRM success: %+v err=%v", res, err)
	}

	// HTTP 400 with NoSegment / NoRoute maps cleanly
	noSegClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockHTTPResponse(400, `{"code":"NoSegment"}`), nil
	})}
	pNS, _ := NewOSRMRoadRouteProvider(noSegClient, "http://127.0.0.1:5000", "driving", "", 10_000)
	if res, _ := pNS.Route(context.Background(), req); res.Status != RoadRouteOutsideCoverage {
		t.Fatalf("expected OutsideCoverage, got %v", res.Status)
	}

	noRouteClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockHTTPResponse(400, `{"code":"NoRoute","message":"Impossible"}`), nil
	})}
	pNR, _ := NewOSRMRoadRouteProvider(noRouteClient, "http://127.0.0.1:5000", "driving", "", 10_000)
	if res, _ := pNR.Route(context.Background(), req); res.Status != RoadRouteNoRoute || res.Message != "Impossible" {
		t.Fatalf("expected NoRoute, got %+v", res)
	}

	// Caller cancellation propagates
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Route(cancelCtx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Client timeout maps to Unavailable
	slowClient := &http.Client{
		Timeout: 30 * time.Millisecond,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
	}
	pSlow, _ := NewOSRMRoadRouteProvider(slowClient, "http://127.0.0.1:5000", "driving", "", 10_000)
	if res, err := pSlow.Route(context.Background(), req); err != nil || res.Status != RoadRouteUnavailable || !strings.Contains(res.Message, "timed out") {
		t.Fatalf("expected timeout Unavailable, got %+v err=%v", res, err)
	}
}

func TestGoogleRoutesRoadRouteProvider(t *testing.T) {
	const key = "secret-test-key"
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Goog-Api-Key") != key {
			t.Fatalf("missing API key header")
		}
		return mockHTTPResponse(200, `{"routes":[{"distanceMeters":157000,"duration":"7200s","polyline":{"geoJsonLinestring":{"type":"LineString","coordinates":[[0,0],[0.5,0.5],[1,1]]}}}]}`), nil
	})}
	p, err := NewGoogleRoutesRoadRouteProvider(client, key, "drive", 10_000, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Route(context.Background(), RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{0, 0}},
		To:       ResolvedLocation{Coordinate: Coordinate{1, 1}},
	})
	if err != nil || res.Status != RoadRouteSuccess || *res.DistanceKm != 157.0 || *res.DurationHours != 2.0 || res.Profile != "DRIVE" {
		t.Fatalf("unexpected Google success: %+v err=%v", res, err)
	}

	// Non-JSON 502 error does not leak API key
	errClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return mockHTTPResponse(502, `<html>bad gateway</html>`), nil
	})}
	pErr, _ := NewGoogleRoutesRoadRouteProvider(errClient, key, "DRIVE", 10_000, "")
	if res, _ := pErr.Route(context.Background(), RoadRouteRequest{Sequence: 1, From: ResolvedLocation{Coordinate: Coordinate{0, 0}}, To: ResolvedLocation{Coordinate: Coordinate{1, 1}}}); res.Status != RoadRouteUnavailable || res.Message != "Google Routes returned HTTP 502." || strings.Contains(res.Message, key) {
		t.Fatalf("unexpected Google error: %+v", res)
	}

	// Endpoint snapped beyond limit returns OutsideCoverage
	snapP, _ := NewGoogleRoutesRoadRouteProvider(client, key, "DRIVE", 5_000, "")
	if res, _ := snapP.Route(context.Background(), RoadRouteRequest{Sequence: 1, From: ResolvedLocation{Coordinate: Coordinate{0, 0}}, To: ResolvedLocation{Coordinate: Coordinate{1, 1.1}}}); res.Status != RoadRouteOutsideCoverage {
		t.Fatalf("expected OutsideCoverage, got %+v", res)
	}
}

func TestSyncMovementRejectsProviderAndConcurrency(t *testing.T) {
	stub := &testRoadProvider{dist: 42.0, dur: 0.7}
	legs, _ := ParseMovement("Pickup GBLGW to Port GBFXT Road\nPort GBFXT to Port SGSIN Sea")
	req := NewMovementRequest(legs...)
	req.RoadRouteProvider = stub
	if _, err := CalculateMovement(req); !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected sync rejection when provider configured, got %v", err)
	}

	// Concurrent routing matches sequential results exactly
	pairs := [][2]Coordinate{
		{{5.333333, 43.333333}, {18.366667, -33.916667}},
		{{121.47, 31.23}, {4.48, 51.92}},
		{{139.64, 35.44}, {-118.24, 33.74}},
		{{52.99, 25.01}, {-61.87, 17.15}},
		{{-74.0, 40.7}, {0.0, 51.5}},
	}
	for _, alg := range []string{"dijkstra", "astar"} {
		opts := NewOptions()
		opts.Algorithm = alg
		opts.AddRestrictions(PassageSuez)
		opts.ReturnPassages = true
		expected := make([]string, len(pairs))
		for i, p := range pairs {
			r, err := Calculate(p[0], p[1], opts)
			if err != nil {
				t.Fatal(err)
			}
			expected[i] = fmt.Sprintf("%.9f|%.9f|%d|%s", r.Properties.Length, r.Properties.DurationHours, len(r.Geometry.Positions()), strings.Join(*r.Properties.TraversedPassages, ","))
		}
		actual := make([]string, 100)
		var wg sync.WaitGroup
		var errs atomic.Int64
		for i := range actual {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				p := pairs[idx%len(pairs)]
				r, err := Calculate(p[0], p[1], opts)
				if err != nil {
					errs.Add(1)
					return
				}
				actual[idx] = fmt.Sprintf("%.9f|%.9f|%d|%s", r.Properties.Length, r.Properties.DurationHours, len(r.Geometry.Positions()), strings.Join(*r.Properties.TraversedPassages, ","))
			}(i)
		}
		wg.Wait()
		if errs.Load() != 0 {
			t.Fatalf("concurrent routing had %d errors", errs.Load())
		}
		for i, got := range actual {
			if got != expected[i%len(pairs)] {
				t.Fatalf("%s parallel query %d mismatch: got %q want %q", alg, i, got, expected[i%len(pairs)])
			}
		}
	}

	// Lazy engine invokes factories exactly once under contention
	var graphBuilds, portBuilds atomic.Int64
	lazy, err := NewLazyEngine(
		func() (*MaritimeGraph, error) {
			graphBuilds.Add(1)
			g := NewMaritimeGraph()
			_ = g.AddEdge(Coordinate{0, 0}, Coordinate{1, 0}, nil, "")
			_ = g.BuildIndex()
			return g, nil
		},
		func() (*PortDatabase, error) {
			portBuilds.Add(1)
			return NewPortDatabase(nil)
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	startCh := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			opts := NewOptions()
			opts.IncludePorts = true
			if _, err := lazy.CalculateRoute(Coordinate{0, 0}, Coordinate{1, 0}, opts); err != nil {
				t.Errorf("lazy CalculateRoute error: %v", err)
			}
		}()
	}
	close(startCh)
	wg.Wait()
	if graphBuilds.Load() != 1 || portBuilds.Load() != 1 {
		t.Fatalf("expected 1 build each, got graph=%d ports=%d", graphBuilds.Load(), portBuilds.Load())
	}
}

type testRoadProvider struct {
	dist  float64
	dur   float64
	calls atomic.Int64
}

func (p *testRoadProvider) Route(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error) {
	p.calls.Add(1)
	d := p.dist
	h := p.dur
	return &RoadRouteResult{Status: RoadRouteSuccess, DistanceKm: &d, DurationHours: &h, Source: "fixed"}, nil
}
