package caching

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

// MaximumTimeToLive is the longest TTL accepted (100 years / 36,525 days).
const MaximumTimeToLive = 36_525 * 24 * time.Hour

// RoadRouteCache stores road-route results for CachingRoadRouteProvider.
// Implementations must be safe for concurrent use and should return store errors
// so CachingRoadRouteProvider can report them and fall back to the wrapped provider.
// Get must return nil, nil when key is absent or expired, not an error.
type RoadRouteCache interface {
	Get(ctx context.Context, key RoadRouteCacheKey) (*traderouter.RoadRouteResult, error)
	Set(ctx context.Context, key RoadRouteCacheKey, result *traderouter.RoadRouteResult, ttl time.Duration) error
}

// RoadRouteCacheKey uniquely identifies a cached road route by partition and rounded endpoints.
type RoadRouteCacheKey struct {
	Partition string
	From      traderouter.Coordinate
	To        traderouter.Coordinate
	Value     string
}

// String returns the canonical string key "partition|lon,lat|lon,lat".
func (k RoadRouteCacheKey) String() string {
	return k.Value
}

// CreateCacheKey validates partition and coordinateDecimals and constructs a normalized cache key.
func CreateCacheKey(partition string, req traderouter.RoadRouteRequest, coordinateDecimals int) (RoadRouteCacheKey, error) {
	if err := validatePartition(partition); err != nil {
		return RoadRouteCacheKey{}, err
	}
	if err := validateCoordinateDecimals(coordinateDecimals); err != nil {
		return RoadRouteCacheKey{}, err
	}
	return createValidatedKey(strings.TrimSpace(partition), req, coordinateDecimals)
}

func createValidatedKey(partition string, req traderouter.RoadRouteRequest, decimals int) (RoadRouteCacheKey, error) {
	if err := req.From.Coordinate.Validate(); err != nil {
		return RoadRouteCacheKey{}, err
	}
	if err := req.To.Coordinate.Validate(); err != nil {
		return RoadRouteCacheKey{}, err
	}
	from := roundCoord(req.From.Coordinate, decimals)
	to := roundCoord(req.To.Coordinate, decimals)
	val := partition + "|" + formatKeyFloat(from.Longitude) + "," + formatKeyFloat(from.Latitude) +
		"|" + formatKeyFloat(to.Longitude) + "," + formatKeyFloat(to.Latitude)
	return RoadRouteCacheKey{
		Partition: partition,
		From:      from,
		To:        to,
		Value:     val,
	}, nil
}

func roundCoord(c traderouter.Coordinate, decimals int) traderouter.Coordinate {
	normLon := c.WithNormalizedLongitude().Longitude
	lon := roundAwayFromZero(normLon, decimals)
	if lon >= 180.0 {
		lon -= 360.0
	}
	lat := roundAwayFromZero(c.Latitude, decimals)
	return traderouter.Coordinate{
		Longitude: lon + 0.0,
		Latitude:  lat + 0.0,
	}
}

func roundAwayFromZero(v float64, decimals int) float64 {
	if decimals <= 0 {
		return math.Round(v) + 0.0
	}
	scale := math.Pow10(decimals)
	return math.Round(v*scale)/scale + 0.0
}

func formatKeyFloat(v float64) string {
	return strconv.FormatFloat(v+0.0, 'f', -1, 64)
}

func validatePartition(partition string) error {
	if strings.TrimSpace(partition) == "" {
		return fmt.Errorf("%w: The cache partition cannot be blank.", traderouter.ErrInvalidArgument)
	}
	if strings.ContainsRune(partition, '|') {
		return fmt.Errorf("%w: The cache partition cannot contain '|', which separates the parts of a key.", traderouter.ErrInvalidArgument)
	}
	return nil
}

func validateCoordinateDecimals(decimals int) error {
	if decimals < 0 || decimals > 10 {
		return fmt.Errorf("%w: Coordinates can be rounded to between 0 and 10 decimal places.", traderouter.ErrOutOfRange)
	}
	return nil
}

func validateTTL(ttl time.Duration, name string) error {
	if ttl <= 0 || ttl > MaximumTimeToLive {
		return fmt.Errorf("%w: %s must be positive and at most 36,525 days.", traderouter.ErrOutOfRange, name)
	}
	return nil
}

// RoadRouteCacheOptions configures CachingRoadRouteProvider.
type RoadRouteCacheOptions struct {
	Partition          string
	TimeToLive         time.Duration
	NegativeTimeToLive *time.Duration
	CoordinateDecimals int
	CacheGeometry      bool
	OnCacheError       func(error)
}

// NewRoadRouteCacheOptions returns options with defaults (CoordinateDecimals: 5, CacheGeometry: true).
func NewRoadRouteCacheOptions(partition string, ttl time.Duration) RoadRouteCacheOptions {
	return RoadRouteCacheOptions{
		Partition:          partition,
		TimeToLive:         ttl,
		CoordinateDecimals: 5,
		CacheGeometry:      true,
	}
}

// CachingRoadRouteProvider wraps a RoadRouteProvider and serves repeated legs from a RoadRouteCache.
type CachingRoadRouteProvider struct {
	inner     traderouter.RoadRouteProvider
	cache     RoadRouteCache
	options   RoadRouteCacheOptions
	partition string
}

// NewCachingRoadRouteProvider validates dependencies and options and constructs a caching provider.
func NewCachingRoadRouteProvider(
	inner traderouter.RoadRouteProvider,
	cache RoadRouteCache,
	opts RoadRouteCacheOptions,
) (*CachingRoadRouteProvider, error) {
	if inner == nil {
		return nil, fmt.Errorf("%w: inner provider cannot be nil", traderouter.ErrInvalidArgument)
	}
	if cache == nil {
		return nil, fmt.Errorf("%w: cache cannot be nil", traderouter.ErrInvalidArgument)
	}
	if err := validatePartition(opts.Partition); err != nil {
		return nil, err
	}
	if err := validateTTL(opts.TimeToLive, "TimeToLive"); err != nil {
		return nil, err
	}
	if opts.NegativeTimeToLive != nil {
		if err := validateTTL(*opts.NegativeTimeToLive, "NegativeTimeToLive"); err != nil {
			return nil, err
		}
	}
	if err := validateCoordinateDecimals(opts.CoordinateDecimals); err != nil {
		return nil, err
	}
	return &CachingRoadRouteProvider{
		inner:     inner,
		cache:     cache,
		options:   opts,
		partition: strings.TrimSpace(opts.Partition),
	}, nil
}

// Route serves a cached result when usable, otherwise calls the wrapped provider and caches the outcome.
func (p *CachingRoadRouteProvider) Route(ctx context.Context, req traderouter.RoadRouteRequest) (*traderouter.RoadRouteResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key, err := createValidatedKey(p.partition, req, p.options.CoordinateDecimals)
	if err != nil {
		return nil, err
	}

	var cached *traderouter.RoadRouteResult
	cached, err = p.cache.Get(ctx, key)
	if err != nil {
		if isCallerCancelled(err, ctx) {
			return nil, ctx.Err()
		}
		p.reportCacheError(err)
		cached = nil
	}

	if cached != nil {
		if isUsable(cached) {
			return cached, nil
		}
		p.reportCacheError(fmt.Errorf("%w: The cache returned an unusable %s result for '%s'; the leg was routed again.",
			traderouter.ErrInvalidData, cached.Status.String(), key.Value))
	}

	result, err := p.inner.Route(ctx, req)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	ttl, shouldStore := p.ttlFor(result)
	if !shouldStore {
		return result, nil
	}

	toStore := result
	if !p.options.CacheGeometry {
		cp := *result
		cp.Geometry = nil
		toStore = &cp
	}
	if err := p.cache.Set(ctx, key, toStore, ttl); err != nil {
		if isCallerCancelled(err, ctx) {
			return nil, ctx.Err()
		}
		p.reportCacheError(err)
	}
	return result, nil
}

func (p *CachingRoadRouteProvider) ttlFor(result *traderouter.RoadRouteResult) (time.Duration, bool) {
	switch result.Status {
	case traderouter.RoadRouteSuccess:
		if result.DistanceKm != nil {
			return p.options.TimeToLive, true
		}
		return 0, false
	case traderouter.RoadRouteNoRoute, traderouter.RoadRouteOutsideCoverage:
		if p.options.NegativeTimeToLive != nil {
			return *p.options.NegativeTimeToLive, true
		}
		return 0, false
	default:
		return 0, false
	}
}

// isUsable mirrors the engine's validation checks (including non-zero distance with non-positive duration
// and geometry coordinate validation) so corrupt or stale cache entries are re-routed instead of failing.
func isUsable(res *traderouter.RoadRouteResult) bool {
	if strings.TrimSpace(res.Source) == "" {
		return false
	}
	switch res.Status {
	case traderouter.RoadRouteSuccess:
		if res.DistanceKm == nil || math.IsNaN(*res.DistanceKm) || math.IsInf(*res.DistanceKm, 0) || *res.DistanceKm < 0.0 {
			return false
		}
		if res.DurationHours != nil && (math.IsNaN(*res.DurationHours) || math.IsInf(*res.DurationHours, 0) || *res.DurationHours < 0.0) {
			return false
		}
		if *res.DistanceKm > 0.0 && res.DurationHours != nil && *res.DurationHours <= 0.0 {
			return false
		}
		if len(res.Geometry) == 1 {
			return false
		}
		for _, c := range res.Geometry {
			if err := c.Validate(); err != nil {
				return false
			}
		}
		return true
	case traderouter.RoadRouteNoRoute, traderouter.RoadRouteOutsideCoverage:
		return true
	default:
		return false
	}
}

func (p *CachingRoadRouteProvider) reportCacheError(err error) {
	if p.options.OnCacheError == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	p.options.OnCacheError(err)
}

func isCallerCancelled(err error, ctx context.Context) bool {
	return ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded))
}
