//go:build live

package caching

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

type liveCountingProvider struct {
	inner traderouter.RoadRouteProvider
	calls atomic.Int64
}

func (p *liveCountingProvider) Route(ctx context.Context, req traderouter.RoadRouteRequest) (*traderouter.RoadRouteResult, error) {
	p.calls.Add(1)
	return p.inner.Route(ctx, req)
}

func TestGoogleRoutesLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("TRADEROUTER_GOOGLE_MAPS_API_KEY"))
	if key == "" {
		t.Fatal("TRADEROUTER_GOOGLE_MAPS_API_KEY must be set when running with -tags=live")
	}

	raw, err := traderouter.NewGoogleRoutesRoadRouteProvider(&http.Client{Timeout: 15 * time.Second}, key, "DRIVE", 10_000, "")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider: %v", err)
	}
	counted := &liveCountingProvider{inner: raw}
	store, err := NewDistributedRoadRouteCache(NewMemoryByteCache(), DefaultKeyPrefix)
	if err != nil {
		t.Fatalf("NewDistributedRoadRouteCache: %v", err)
	}
	cached, err := NewCachingRoadRouteProvider(counted, store, NewRoadRouteCacheOptions("google-live-test", 24*time.Hour))
	if err != nil {
		t.Fatalf("NewCachingRoadRouteProvider: %v", err)
	}

	tonnes := 20.0
	plan := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeRoad)
	if plan.Err() != nil {
		t.Fatalf("PlanFrom: %v", plan.Err())
	}

	makeReq := func(mode traderouter.RoadRoutingMode, legs []*traderouter.MovementLeg) *traderouter.MovementRequest {
		req := traderouter.NewMovementRequest(legs...)
		req.CargoTonnes = &tonnes
		req.RoadRouteProvider = cached
		req.RoadRoutingMode = mode
		return req
	}

	// 1. Live Google Routes call (cache miss).
	first, err := traderouter.CalculateMovementContext(context.Background(), makeReq(traderouter.RoadRoutingRequireNetwork, plan.Legs()))
	if err != nil {
		t.Fatalf("first GBLGW->GBLHR movement failed: %v", err)
	}
	if len(first.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(first.Legs))
	}
	leg1 := first.Legs[0]
	var basis, source string
	if leg1.Feature.Properties.DistanceBasis != nil {
		basis = *leg1.Feature.Properties.DistanceBasis
	}
	if leg1.Feature.Properties.DistanceSource != nil {
		source = *leg1.Feature.Properties.DistanceSource
	}
	if basis != "road_network" || source != "google-routes" {
		t.Fatalf("unexpected basis/source: %q / %q", basis, source)
	}
	if leg1.Length() <= 30.0 || leg1.Length() >= 120.0 {
		t.Fatalf("unexpected GBLGW->GBLHR road distance: %.2f km", leg1.Length())
	}
	if leg1.DurationHours() <= 0 {
		t.Fatalf("expected positive duration, got %v", leg1.DurationHours())
	}
	ls, ok := leg1.Feature.Geometry.(*traderouter.LineString)
	if !ok || len(ls.Positions()) < 2 {
		t.Fatalf("expected non-empty LineString geometry, got %T", leg1.Feature.Geometry)
	}
	if counted.calls.Load() != 1 {
		t.Fatalf("expected 1 upstream call on first request, got %d", counted.calls.Load())
	}

	// 2. Repeated movement should be served from DistributedRoadRouteCache.
	second, err := traderouter.CalculateMovementContext(context.Background(), makeReq(traderouter.RoadRoutingRequireNetwork, plan.Legs()))
	if err != nil {
		t.Fatalf("second GBLGW->GBLHR movement failed: %v", err)
	}
	if counted.calls.Load() != 1 {
		t.Fatalf("expected cache hit (1 total upstream call), got %d", counted.calls.Load())
	}
	if second.Legs[0].Length() != leg1.Length() {
		t.Fatalf("cached distance mismatch: first=%.6f second=%.6f", leg1.Length(), second.Legs[0].Length())
	}

	// 3. Unroutable transoceanic road leg reports ErrInvalidOperation (NoRoute) even when fallback is allowed.
	oceanPlan := traderouter.PlanFrom(traderouter.AirportWaypoint("GBLHR")).
		PickupTo(traderouter.AirportWaypoint("USJFK"), traderouter.ModeRoad)
	if oceanPlan.Err() != nil {
		t.Fatalf("ocean plan: %v", oceanPlan.Err())
	}
	_, err = traderouter.CalculateMovementContext(context.Background(), makeReq(traderouter.RoadRoutingPreferNetworkThenEstimate, oceanPlan.Legs()))
	if !errors.Is(err, traderouter.ErrInvalidOperation) || !strings.Contains(err.Error(), "has no route according to google-routes") {
		t.Fatalf("expected ErrInvalidOperation for NoRoute from google-routes, got %v", err)
	}
	t.Logf("GBLGW->GBLHR: %.2f km, %.2f h, %d points (cache hit verified, calls=%d)", leg1.Length(), leg1.DurationHours(), len(ls.Positions()), counted.calls.Load())
	t.Logf("GBLHR->USJFK NoRoute: %v", err)
}
