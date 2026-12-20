package caching

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

type countingProvider struct {
	res   *traderouter.RoadRouteResult
	calls atomic.Int64
}

func (p *countingProvider) Route(ctx context.Context, req traderouter.RoadRouteRequest) (*traderouter.RoadRouteResult, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	p.calls.Add(1)
	return p.res, nil
}

func sampleSuccess() *traderouter.RoadRouteResult {
	d := 157.0
	h := 2.0
	return &traderouter.RoadRouteResult{
		Status:        traderouter.RoadRouteSuccess,
		DistanceKm:    &d,
		DurationHours: &h,
		Geometry: []traderouter.Coordinate{
			{Longitude: 0, Latitude: 0},
			{Longitude: 0.5, Latitude: 0.5},
			{Longitude: 1, Latitude: 1},
		},
		Source:  "osrm",
		Profile: "driving",
	}
}

func sampleReq(seq int, from, to traderouter.Coordinate) traderouter.RoadRouteRequest {
	return traderouter.RoadRouteRequest{
		Sequence: seq,
		From:     traderouter.ResolvedLocation{Code: "FROM", Coordinate: from},
		To:       traderouter.ResolvedLocation{Code: "TO", Coordinate: to},
	}
}

func TestCachingServesRepeatedLegsAndNormalizesKeys(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	mem := NewMemoryByteCache()
	store, err := NewDistributedRoadRouteCache(mem, DefaultKeyPrefix)
	if err != nil {
		t.Fatal(err)
	}
	opts := NewRoadRouteCacheOptions("osrm-driving-test", 30*24*time.Hour)
	provider, err := NewCachingRoadRouteProvider(inner, store, opts)
	if err != nil {
		t.Fatal(err)
	}

	req1 := sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 1, Latitude: 1})
	req2 := sampleReq(3, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 1, Latitude: 1})
	first, err := provider.Route(context.Background(), req1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := provider.Route(context.Background(), req2)
	if err != nil {
		t.Fatal(err)
	}
	if inner.calls.Load() != 1 || *second.DistanceKm != *first.DistanceKm || len(second.Geometry) != 3 {
		t.Fatalf("expected cache hit: calls=%d second=%+v", inner.calls.Load(), second)
	}

	// Equivalent longitudes map to same key
	_, _ = provider.Route(context.Background(), sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 181, Latitude: 10}))
	_, _ = provider.Route(context.Background(), sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: -179, Latitude: 10}))
	_, _ = provider.Route(context.Background(), sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 180, Latitude: 10}))
	_, _ = provider.Route(context.Background(), sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: -180, Latitude: 10}))
	if inner.calls.Load() != 3 {
		t.Fatalf("expected 3 total calls with equivalent longitudes, got %d", inner.calls.Load())
	}

	key, err := CreateCacheKey(" osrm-driving ", sampleReq(1, traderouter.Coordinate{Longitude: -0.190284, Latitude: 51.148065}, traderouter.Coordinate{Longitude: 0.1, Latitude: -0.000001}), 5)
	if err != nil || key.Value != "osrm-driving|-0.19028,51.14807|0.1,0" {
		t.Fatalf("unexpected cache key: %+v err=%v", key, err)
	}
}

type staticCache struct {
	stored *traderouter.RoadRouteResult
}

func (s *staticCache) Get(ctx context.Context, key RoadRouteCacheKey) (*traderouter.RoadRouteResult, error) {
	return s.stored, nil
}
func (s *staticCache) Set(ctx context.Context, key RoadRouteCacheKey, result *traderouter.RoadRouteResult, ttl time.Duration) error {
	return nil
}

func TestCachingIsUsableRejectsCorruptEntries(t *testing.T) {
	dist := 10.0
	zero := 0.0
	inf := math.Inf(1)
	unusable := []*traderouter.RoadRouteResult{
		{Status: traderouter.RoadRouteSuccess, DistanceKm: &dist, DurationHours: &zero, Source: "osrm"},
		{Status: traderouter.RoadRouteSuccess, DistanceKm: &dist, DurationHours: &inf, Source: "osrm"},
		{Status: traderouter.RoadRouteSuccess, DistanceKm: &dist, Geometry: []traderouter.Coordinate{{Longitude: 0, Latitude: 95}, {Longitude: 1, Latitude: 1}}, Source: "osrm"},
		{Status: traderouter.RoadRouteSuccess, DistanceKm: &dist, Geometry: []traderouter.Coordinate{{Longitude: 0, Latitude: 0}}, Source: "osrm"},
		{Status: traderouter.RoadRouteSuccess, DistanceKm: &dist, Source: " "},
		{Status: traderouter.RoadRouteUnavailable, Source: "osrm"},
	}
	for i, bad := range unusable {
		inner := &countingProvider{res: sampleSuccess()}
		var reported error
		opts := NewRoadRouteCacheOptions("p", time.Hour)
		opts.OnCacheError = func(err error) { reported = err }
		p, err := NewCachingRoadRouteProvider(inner, &staticCache{stored: bad}, opts)
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Route(context.Background(), sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 1, Latitude: 1}))
		if err != nil || *res.DistanceKm != 157.0 || inner.calls.Load() != 1 || !errors.Is(reported, traderouter.ErrInvalidData) {
			t.Fatalf("case %d failed: calls=%d reported=%v err=%v", i, inner.calls.Load(), reported, err)
		}
	}
}

func TestDistributedCacheVersioningAndCorruptJSON(t *testing.T) {
	mem := NewMemoryByteCache()
	store, _ := NewDistributedRoadRouteCache(mem, DefaultKeyPrefix)
	key, _ := CreateCacheKey("p", sampleReq(1, traderouter.Coordinate{Longitude: 0, Latitude: 0}, traderouter.Coordinate{Longitude: 1, Latitude: 1}), 5)

	// Future payload version treated as cache miss
	_ = mem.Set(context.Background(), DefaultKeyPrefix+key.Value, []byte(`{"v":2,"status":"Success","source":"osrm"}`), time.Hour)
	if res, err := store.Get(context.Background(), key); err != nil || res != nil {
		t.Fatalf("expected nil miss for v2, got %+v err=%v", res, err)
	}

	// Corrupt entries return ErrInvalidData
	badPayloads := []string{
		"not json",
		"null",
		`{"status":"Success","source":"osrm","distanceKm":1}`,
		`{"v":1,"status":"Success"}`,
		`{"v":1,"status":"Success","source":"osrm","geometry":[0,0,1]}`,
		`{"v":1,"status":"Sideways","source":"osrm"}`,
	}
	for _, raw := range badPayloads {
		_ = mem.Set(context.Background(), DefaultKeyPrefix+key.Value, []byte(raw), time.Hour)
		if _, err := store.Get(context.Background(), key); !errors.Is(err, traderouter.ErrInvalidData) {
			t.Fatalf("expected ErrInvalidData for %s, got %v", raw, err)
		}
	}
}
