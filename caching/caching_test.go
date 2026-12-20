package caching

import (
	"context"
	"errors"
	"io"
	"math"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

const thirtyDays = 30 * 24 * time.Hour

func f64p(v float64) *float64 { return &v }

type countingProvider struct {
	res   *traderouter.RoadRouteResult
	calls atomic.Int64
}

func (p *countingProvider) Route(ctx context.Context, req traderouter.RoadRouteRequest) (*traderouter.RoadRouteResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.calls.Add(1)
	return p.res, nil
}

type recordedWrite struct {
	key    RoadRouteCacheKey
	result *traderouter.RoadRouteResult
	ttl    time.Duration
}

type recordingStore struct {
	stored *traderouter.RoadRouteResult
	writes []recordedWrite
}

func (s *recordingStore) Get(_ context.Context, _ RoadRouteCacheKey) (*traderouter.RoadRouteResult, error) {
	return s.stored, nil
}

func (s *recordingStore) Set(_ context.Context, key RoadRouteCacheKey, result *traderouter.RoadRouteResult, ttl time.Duration) error {
	s.writes = append(s.writes, recordedWrite{key: key, result: result, ttl: ttl})
	return nil
}

type failingStore struct{}

func (failingStore) Get(_ context.Context, _ RoadRouteCacheKey) (*traderouter.RoadRouteResult, error) {
	return nil, io.ErrUnexpectedEOF
}

func (failingStore) Set(_ context.Context, _ RoadRouteCacheKey, _ *traderouter.RoadRouteResult, _ time.Duration) error {
	return io.ErrUnexpectedEOF
}

type recordingByteCache struct {
	inner   *MemoryByteCache
	lastKey string
	lastTTL time.Duration
}

func (c *recordingByteCache) Get(ctx context.Context, key string) ([]byte, error) {
	return c.inner.Get(ctx, key)
}

func (c *recordingByteCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	c.lastKey = key
	c.lastTTL = ttl
	return c.inner.Set(ctx, key, value, ttl)
}

func sampleSuccess() *traderouter.RoadRouteResult {
	return &traderouter.RoadRouteResult{
		Status:        traderouter.RoadRouteSuccess,
		DistanceKm:    f64p(157.0),
		DurationHours: f64p(2.0),
		Geometry: []traderouter.Coordinate{
			{Longitude: 0, Latitude: 0},
			{Longitude: 0.5, Latitude: 0.5},
			{Longitude: 1, Latitude: 1},
		},
		Source:  "osrm",
		Profile: "driving",
	}
}

func defaultCacheOptions() RoadRouteCacheOptions {
	return NewRoadRouteCacheOptions("osrm-driving-test", thirtyDays)
}

func createProvider(
	t *testing.T,
	inner traderouter.RoadRouteProvider,
	store RoadRouteCache,
	configure func(*RoadRouteCacheOptions),
) *CachingRoadRouteProvider {
	t.Helper()
	opts := defaultCacheOptions()
	if configure != nil {
		configure(&opts)
	}
	p, err := NewCachingRoadRouteProvider(inner, store, opts)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func createReq(seq int, from, to *traderouter.Coordinate) traderouter.RoadRouteRequest {
	f := traderouter.Coordinate{Longitude: 0, Latitude: 0}
	if from != nil {
		f = *from
	}
	dst := traderouter.Coordinate{Longitude: 1, Latitude: 1}
	if to != nil {
		dst = *to
	}
	return traderouter.RoadRouteRequest{
		Sequence: seq,
		From:     traderouter.ResolvedLocation{Code: "FROM", Name: "From", Coordinate: f, Source: "test"},
		To:       traderouter.ResolvedLocation{Code: "TO", Name: "To", Coordinate: dst, Source: "test"},
	}
}

func defaultKey(t *testing.T) RoadRouteCacheKey {
	t.Helper()
	k, err := CreateCacheKey("osrm-driving-test", createReq(1, nil, nil), 5)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func newDistStore(t *testing.T) *DistributedRoadRouteCache {
	t.Helper()
	s, err := NewDistributedRoadRouteCache(NewMemoryByteCache(), DefaultKeyPrefix)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCaching_RouteServesRepeatedLegFromCache(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, newDistStore(t), nil)

	first, err := provider.Route(context.Background(), createReq(1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	second, err := provider.Route(context.Background(), createReq(3, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if inner.calls.Load() != 1 {
		t.Fatalf("expected 1 call, got %d", inner.calls.Load())
	}
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("cached result mismatch: first=%+v second=%+v", first, second)
	}
}

func TestCaching_RouteKeepsDifferentEndpointsAndPartitionsApart(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	store := newDistStore(t)
	provider := createProvider(t, inner, store, nil)
	otherPartition := createProvider(t, inner, store, func(o *RoadRouteCacheOptions) {
		o.Partition = "osrm-driving-other"
	})

	if _, err := provider.Route(context.Background(), createReq(1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Route(context.Background(), createReq(1, nil, &traderouter.Coordinate{Longitude: 1, Latitude: 1.001})); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Route(context.Background(), createReq(1, &traderouter.Coordinate{Longitude: 1, Latitude: 1}, &traderouter.Coordinate{Longitude: 0, Latitude: 0})); err != nil {
		t.Fatal(err)
	}
	if _, err := otherPartition.Route(context.Background(), createReq(1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if inner.calls.Load() != 4 {
		t.Fatalf("expected 4 calls, got %d", inner.calls.Load())
	}
}

func TestCaching_RouteSharesEntryBetweenCoordinatesThatRoundTogether(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, newDistStore(t), func(o *RoadRouteCacheOptions) {
		o.CoordinateDecimals = 3
	})
	if _, err := provider.Route(context.Background(), createReq(1, &traderouter.Coordinate{Longitude: -0.0001, Latitude: 0.0002}, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Route(context.Background(), createReq(1, &traderouter.Coordinate{Longitude: 0.0001, Latitude: -0.0002}, nil)); err != nil {
		t.Fatal(err)
	}
	if inner.calls.Load() != 1 {
		t.Fatalf("expected 1 call, got %d", inner.calls.Load())
	}
}

func TestCaching_RouteStoresSuccessForTimeToLive(t *testing.T) {
	store := &recordingStore{}
	provider := createProvider(t, &countingProvider{res: sampleSuccess()}, store, nil)
	if _, err := provider.Route(context.Background(), createReq(1, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if len(store.writes) != 1 || store.writes[0].ttl != thirtyDays {
		t.Fatalf("unexpected writes: %+v", store.writes)
	}
}

func TestCaching_RouteStoresNegativeResultsOnlyWhenNegativeTTLIsSet(t *testing.T) {
	for _, status := range []traderouter.RoadRouteStatus{traderouter.RoadRouteNoRoute, traderouter.RoadRouteOutsideCoverage} {
		t.Run(status.String(), func(t *testing.T) {
			res := &traderouter.RoadRouteResult{Status: status, Source: "osrm", Message: "No route."}
			withoutStore := &recordingStore{}
			withStore := &recordingStore{}

			if _, err := createProvider(t, &countingProvider{res: res}, withoutStore, nil).Route(context.Background(), createReq(1, nil, nil)); err != nil {
				t.Fatal(err)
			}
			negTTL := 24 * time.Hour
			if _, err := createProvider(t, &countingProvider{res: res}, withStore, func(o *RoadRouteCacheOptions) {
				o.NegativeTimeToLive = &negTTL
			}).Route(context.Background(), createReq(1, nil, nil)); err != nil {
				t.Fatal(err)
			}
			if len(withoutStore.writes) != 0 {
				t.Fatalf("expected no writes without NegativeTimeToLive")
			}
			if len(withStore.writes) != 1 || withStore.writes[0].ttl != negTTL {
				t.Fatalf("unexpected writes with NegativeTimeToLive: %+v", withStore.writes)
			}
		})
	}
}

func TestCaching_RouteNeverStoresUnavailableResult(t *testing.T) {
	store := &recordingStore{}
	inner := &countingProvider{res: &traderouter.RoadRouteResult{Status: traderouter.RoadRouteUnavailable, Source: "osrm", Message: "Timed out."}}
	negTTL := 24 * time.Hour
	provider := createProvider(t, inner, store, func(o *RoadRouteCacheOptions) {
		o.NegativeTimeToLive = &negTTL
	})
	_, _ = provider.Route(context.Background(), createReq(1, nil, nil))
	_, _ = provider.Route(context.Background(), createReq(1, nil, nil))
	if len(store.writes) != 0 || inner.calls.Load() != 2 {
		t.Fatalf("writes=%d calls=%d", len(store.writes), inner.calls.Load())
	}
}

func TestCaching_RouteLeavesGeometryOutOfStoreWhenAsked(t *testing.T) {
	store := &recordingStore{}
	provider := createProvider(t, &countingProvider{res: sampleSuccess()}, store, func(o *RoadRouteCacheOptions) {
		o.CacheGeometry = false
	})
	res, err := provider.Route(context.Background(), createReq(1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Geometry) == 0 {
		t.Fatalf("expected caller result to retain geometry")
	}
	if len(store.writes) != 1 || store.writes[0].result.Geometry != nil {
		t.Fatalf("expected stored geometry to be nil: %+v", store.writes)
	}
}

func TestCaching_RouteRoutesWithoutCacheWhenStoreFails(t *testing.T) {
	var errs []error
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, failingStore{}, func(o *RoadRouteCacheOptions) {
		o.OnCacheError = func(err error) { errs = append(errs, err) }
	})
	res, err := provider.Route(context.Background(), createReq(1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != traderouter.RoadRouteSuccess || inner.calls.Load() != 1 || len(errs) != 2 {
		t.Fatalf("status=%v calls=%d errs=%v", res.Status, inner.calls.Load(), errs)
	}
	for _, e := range errs {
		if !errors.Is(e, io.ErrUnexpectedEOF) {
			t.Fatalf("unexpected error type: %v", e)
		}
	}
}

func TestCaching_RouteRoutesAgainWhenStoreReturnsUnusableResult(t *testing.T) {
	var errs []error
	store := &recordingStore{stored: &traderouter.RoadRouteResult{Status: traderouter.RoadRouteUnavailable, Source: "osrm"}}
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, store, func(o *RoadRouteCacheOptions) {
		o.OnCacheError = func(err error) { errs = append(errs, err) }
	})
	res, err := provider.Route(context.Background(), createReq(1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != traderouter.RoadRouteSuccess || inner.calls.Load() != 1 || len(errs) != 1 || !errors.Is(errs[0], traderouter.ErrInvalidData) {
		t.Fatalf("status=%v calls=%d errs=%v", res.Status, inner.calls.Load(), errs)
	}
}

func TestCaching_RouteRoutesAgainWhenStoredSuccessFailsEngineChecks(t *testing.T) {
	cases := []struct {
		name   string
		stored *traderouter.RoadRouteResult
	}{
		{"negative_dist", &traderouter.RoadRouteResult{Status: traderouter.RoadRouteSuccess, DistanceKm: f64p(-1.0), Source: "osrm"}},
		{"nan_dist", &traderouter.RoadRouteResult{Status: traderouter.RoadRouteSuccess, DistanceKm: f64p(math.NaN()), Source: "osrm"}},
		{"inf_dur", &traderouter.RoadRouteResult{Status: traderouter.RoadRouteSuccess, DistanceKm: f64p(10.0), DurationHours: f64p(math.Inf(1)), Source: "osrm"}},
		{"short_geom", &traderouter.RoadRouteResult{Status: traderouter.RoadRouteSuccess, DistanceKm: f64p(10.0), Geometry: []traderouter.Coordinate{{Longitude: 0, Latitude: 0}}, Source: "osrm"}},
		{"blank_source", &traderouter.RoadRouteResult{Status: traderouter.RoadRouteSuccess, DistanceKm: f64p(10.0), Source: " "}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var errs []error
			inner := &countingProvider{res: sampleSuccess()}
			provider := createProvider(t, inner, &recordingStore{stored: tc.stored}, func(o *RoadRouteCacheOptions) {
				o.OnCacheError = func(err error) { errs = append(errs, err) }
			})
			res, err := provider.Route(context.Background(), createReq(1, nil, nil))
			if err != nil {
				t.Fatal(err)
			}
			if *res.DistanceKm != 157.0 || inner.calls.Load() != 1 || len(errs) != 1 || !errors.Is(errs[0], traderouter.ErrInvalidData) {
				t.Fatalf("res=%+v calls=%d errs=%v", res, inner.calls.Load(), errs)
			}
		})
	}
}

func TestCaching_RouteIgnoresPanicsOrErrorsFromErrorCallback(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, failingStore{}, func(o *RoadRouteCacheOptions) {
		o.OnCacheError = func(error) { panic("Logger is down.") }
	})
	res, err := provider.Route(context.Background(), createReq(1, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != traderouter.RoadRouteSuccess || inner.calls.Load() != 1 {
		t.Fatalf("status=%v calls=%d", res.Status, inner.calls.Load())
	}
}

func TestCaching_RouteSharesEntryBetweenEquivalentLongitudes(t *testing.T) {
	cases := [][2]float64{
		{181.0, -179.0},
		{180.0, -180.0},
		{179.999999, -180.0},
	}
	for _, tc := range cases {
		inner := &countingProvider{res: sampleSuccess()}
		provider := createProvider(t, inner, newDistStore(t), nil)
		if _, err := provider.Route(context.Background(), createReq(1, nil, &traderouter.Coordinate{Longitude: tc[0], Latitude: 10})); err != nil {
			t.Fatal(err)
		}
		if _, err := provider.Route(context.Background(), createReq(1, nil, &traderouter.Coordinate{Longitude: tc[1], Latitude: 10})); err != nil {
			t.Fatal(err)
		}
		if inner.calls.Load() != 1 {
			t.Fatalf("lons %v: expected 1 call, got %d", tc, inner.calls.Load())
		}
	}
}

func TestCaching_RouteLetsCallersCancellationPropagate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := createProvider(t, &countingProvider{res: sampleSuccess()}, newDistStore(t), nil)
	_, err := provider.Route(ctx, createReq(1, nil, nil))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCaching_ConstructorRejectsInvalidOptions(t *testing.T) {
	cases := []struct {
		name      string
		partition string
		days      int
		decimals  int
	}{
		{"blank_partition", "", 30, 5},
		{"pipe_partition", "osrm|driving", 30, 5},
		{"zero_ttl", "osrm", 0, 5},
		{"decimals_too_high", "osrm", 30, 11},
		{"decimals_negative", "osrm", 30, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := RoadRouteCacheOptions{
				Partition:          tc.partition,
				TimeToLive:         time.Duration(tc.days) * 24 * time.Hour,
				CoordinateDecimals: tc.decimals,
				CacheGeometry:      true,
			}
			_, err := NewCachingRoadRouteProvider(&countingProvider{res: sampleSuccess()}, &recordingStore{}, opts)
			if !errors.Is(err, traderouter.ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
		})
	}
}

func TestCaching_ConstructorRejectsNonPositiveNegativeTimeToLive(t *testing.T) {
	zero := time.Duration(0)
	opts := defaultCacheOptions()
	opts.NegativeTimeToLive = &zero
	_, err := NewCachingRoadRouteProvider(&countingProvider{res: sampleSuccess()}, &recordingStore{}, opts)
	if !errors.Is(err, traderouter.ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange, got %v", err)
	}
}

func TestCaching_ConstructorRejectsTimeToLiveBeyondMaximum(t *testing.T) {
	opts1 := defaultCacheOptions()
	opts1.TimeToLive = time.Duration(math.MaxInt64)
	if _, err := NewCachingRoadRouteProvider(&countingProvider{res: sampleSuccess()}, &recordingStore{}, opts1); !errors.Is(err, traderouter.ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange for max TTL, got %v", err)
	}

	opts2 := defaultCacheOptions()
	over := MaximumTimeToLive + 24*time.Hour
	opts2.NegativeTimeToLive = &over
	if _, err := NewCachingRoadRouteProvider(&countingProvider{res: sampleSuccess()}, &recordingStore{}, opts2); !errors.Is(err, traderouter.ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange for over-max negative TTL, got %v", err)
	}
}

func TestCaching_DistributedCacheStoresAtMaximumTimeToLive(t *testing.T) {
	store := newDistStore(t)
	k := defaultKey(t)
	if err := store.Set(context.Background(), k, sampleSuccess(), MaximumTimeToLive); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), k)
	if err != nil || got == nil {
		t.Fatalf("expected stored entry at max TTL, got %v err=%v", got, err)
	}
}

func TestCaching_CacheKeyIsCultureInvariantAndRounded(t *testing.T) {
	req := createReq(1,
		&traderouter.Coordinate{Longitude: -0.190284, Latitude: 51.148065},
		&traderouter.Coordinate{Longitude: 0.1, Latitude: -0.000001},
	)
	key, err := CreateCacheKey(" osrm-driving ", req, 5)
	if err != nil {
		t.Fatal(err)
	}
	if key.Value != "osrm-driving|-0.19028,51.14807|0.1,0" || key.Partition != "osrm-driving" {
		t.Fatalf("unexpected key: %+v", key)
	}
}

func TestCaching_DistributedCacheRoundTripsEveryField(t *testing.T) {
	store := newDistStore(t)
	key := defaultKey(t)
	res := &traderouter.RoadRouteResult{
		Status:        traderouter.RoadRouteSuccess,
		DistanceKm:    f64p(64.321),
		DurationHours: f64p(1.05),
		Geometry: []traderouter.Coordinate{
			{Longitude: -0.19028, Latitude: 51.14806},
			{Longitude: -0.3, Latitude: 51.3},
			{Longitude: -0.45, Latitude: 51.46667},
		},
		Source:      "osrm",
		Profile:     "driving",
		DataVersion: "england-260914",
		Message:     "note",
	}
	if err := store.Set(context.Background(), key, res, thirtyDays); err != nil {
		t.Fatal(err)
	}
	read, err := store.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read, res) {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", read, res)
	}
}

func TestCaching_DistributedCacheWritesAbsoluteExpiryUnderPrefixedKey(t *testing.T) {
	raw := &recordingByteCache{inner: NewMemoryByteCache()}
	store, err := NewDistributedRoadRouteCache(raw, "eDC:")
	if err != nil {
		t.Fatal(err)
	}
	key := defaultKey(t)
	if err := store.Set(context.Background(), key, sampleSuccess(), thirtyDays); err != nil {
		t.Fatal(err)
	}
	if raw.lastKey != "eDC:"+key.Value {
		t.Fatalf("lastKey = %q", raw.lastKey)
	}
	if raw.lastTTL != thirtyDays {
		t.Fatalf("lastTTL = %v", raw.lastTTL)
	}
}

func TestCaching_DistributedCacheReturnsNilForMissingOrLaterPayloadVersion(t *testing.T) {
	mem := NewMemoryByteCache()
	store, err := NewDistributedRoadRouteCache(mem, DefaultKeyPrefix)
	if err != nil {
		t.Fatal(err)
	}
	key := defaultKey(t)
	if err := mem.Set(context.Background(), DefaultKeyPrefix+key.Value, []byte(`{"v":2,"status":"Success","source":"osrm"}`), time.Hour); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), key)
	if err != nil || got != nil {
		t.Fatalf("expected (nil, nil) for v2 payload, got (%+v, %v)", got, err)
	}
	otherKey, err := CreateCacheKey("other", createReq(1, nil, nil), 5)
	if err != nil {
		t.Fatal(err)
	}
	got2, err := store.Get(context.Background(), otherKey)
	if err != nil || got2 != nil {
		t.Fatalf("expected (nil, nil) for missing entry, got (%+v, %v)", got2, err)
	}
}

func TestCaching_DistributedCacheErrorsForUnreadableEntry(t *testing.T) {
	payloads := []struct {
		name string
		body string
	}{
		{"not_json", "not json"},
		{"null", "null"},
		{"missing_version", `{"status":"Success","source":"osrm","distanceKm":1}`},
		{"missing_source", `{"v":1,"status":"Success"}`},
		{"odd_geometry", `{"v":1,"status":"Success","source":"osrm","geometry":[0,0,1]}`},
		{"unknown_status", `{"v":1,"status":"Sideways","source":"osrm"}`},
	}
	for _, tc := range payloads {
		t.Run(tc.name, func(t *testing.T) {
			mem := NewMemoryByteCache()
			store, err := NewDistributedRoadRouteCache(mem, DefaultKeyPrefix)
			if err != nil {
				t.Fatal(err)
			}
			key := defaultKey(t)
			if err := mem.Set(context.Background(), DefaultKeyPrefix+key.Value, []byte(tc.body), time.Hour); err != nil {
				t.Fatal(err)
			}
			_, err = store.Get(context.Background(), key)
			if !errors.Is(err, traderouter.ErrInvalidData) {
				t.Fatalf("expected ErrInvalidData for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestCaching_MovementContextUsesCacheForRoadLegs(t *testing.T) {
	inner := &countingProvider{res: sampleSuccess()}
	provider := createProvider(t, inner, newDistStore(t), nil)
	makeReq := func() *traderouter.MovementRequest {
		legs, err := traderouter.ParseMovement("Pickup GBLGW to Airport GBLHR Road")
		if err != nil {
			t.Fatal(err)
		}
		req := traderouter.NewMovementRequest(legs...)
		req.RoadRouteProvider = provider
		req.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		return req
	}
	firstRes, err := traderouter.DefaultEngine().CalculateMovementContext(context.Background(), makeReq())
	if err != nil {
		t.Fatal(err)
	}
	secondRes, err := traderouter.DefaultEngine().CalculateMovementContext(context.Background(), makeReq())
	if err != nil {
		t.Fatal(err)
	}
	first := firstRes.Legs[0]
	second := secondRes.Legs[0]
	if inner.calls.Load() != 1 || second.Length() != first.Length() ||
		*second.Feature.Properties.DistanceSource != "osrm" || *second.Feature.Properties.DistanceBasis != "road_network" {
		t.Fatalf("calls=%d first=%.2f second=%.2f props=%+v", inner.calls.Load(), first.Length(), second.Length(), second.Feature.Properties)
	}
}
