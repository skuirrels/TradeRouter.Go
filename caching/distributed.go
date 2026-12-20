package caching

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

const (
	// DefaultKeyPrefix is prepended to cache keys unless a custom prefix is supplied.
	DefaultKeyPrefix = "traderouter:road-route:"
	payloadVersion   = 1
)

// ByteCache is the minimal interface implemented by distributed byte stores (Redis, PostgreSQL, etc.).
type ByteCache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

type memEntry struct {
	data      []byte
	expiresAt time.Time
}

// MemoryByteCache is a thread-safe, TTL-expiring in-memory ByteCache.
type MemoryByteCache struct {
	mu      sync.RWMutex
	entries map[string]memEntry
}

// NewMemoryByteCache constructs an empty in-memory ByteCache.
func NewMemoryByteCache() *MemoryByteCache {
	return &MemoryByteCache{
		entries: make(map[string]memEntry),
	}
}

// Get returns a copy of the cached value or nil when missing or expired.
func (m *MemoryByteCache) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m.mu.RLock()
	entry, ok := m.entries[key]
	m.mu.RUnlock()
	if !ok {
		return nil, nil
	}
	if time.Now().After(entry.expiresAt) {
		m.mu.Lock()
		if cur, still := m.entries[key]; still && time.Now().After(cur.expiresAt) {
			delete(m.entries, key)
		}
		m.mu.Unlock()
		return nil, nil
	}
	out := make([]byte, len(entry.data))
	copy(out, entry.data)
	return out, nil
}

// Set stores a copy of value under key with an absolute expiry time of now + ttl.
func (m *MemoryByteCache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	cp := make([]byte, len(value))
	copy(cp, value)
	m.mu.Lock()
	m.entries[key] = memEntry{
		data:      cp,
		expiresAt: time.Now().Add(ttl),
	}
	m.mu.Unlock()
	return nil
}

// DistributedRoadRouteCache stores RoadRouteResults as versioned JSON entries in a ByteCache.
// The payload shape is wire-compatible with TradeRouter.Net.Caching.DistributedRoadRouteCache.
type DistributedRoadRouteCache struct {
	cache     ByteCache
	keyPrefix string
}

// NewDistributedRoadRouteCache constructs a store over cache using keyPrefix (may be empty).
func NewDistributedRoadRouteCache(cache ByteCache, keyPrefix string) (*DistributedRoadRouteCache, error) {
	if cache == nil {
		return nil, fmt.Errorf("%w: cache cannot be nil", traderouter.ErrInvalidArgument)
	}
	return &DistributedRoadRouteCache{
		cache:     cache,
		keyPrefix: keyPrefix,
	}, nil
}

// Get loads and decodes the cached result for key. Entries written with a higher payload version
// are treated as absent (nil, nil); corrupt or unversioned entries return ErrInvalidData.
func (d *DistributedRoadRouteCache) Get(ctx context.Context, key RoadRouteCacheKey) (*traderouter.RoadRouteResult, error) {
	payload, err := d.cache.Get(ctx, d.keyPrefix+key.Value)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, nil
	}
	var entry *cachedRoadRoute
	if err := json.Unmarshal(payload, &entry); err != nil {
		return nil, fmt.Errorf("%w: The cached road route for '%s' is not valid JSON: %v",
			traderouter.ErrInvalidData, key.Value, err)
	}
	if entry == nil {
		return nil, fmt.Errorf("%w: The cached road route for '%s' has no recognised payload version.",
			traderouter.ErrInvalidData, key.Value)
	}
	if entry.Version > payloadVersion {
		return nil, nil
	}
	if entry.Version != payloadVersion {
		return nil, fmt.Errorf("%w: The cached road route for '%s' has no recognised payload version.",
			traderouter.ErrInvalidData, key.Value)
	}
	return cachedToResult(entry, key)
}

// Set encodes result as versioned JSON and writes it to the underlying ByteCache with ttl.
func (d *DistributedRoadRouteCache) Set(ctx context.Context, key RoadRouteCacheKey, result *traderouter.RoadRouteResult, ttl time.Duration) error {
	if result == nil {
		return fmt.Errorf("%w: result cannot be nil", traderouter.ErrInvalidArgument)
	}
	if err := validateTTL(ttl, "ttl"); err != nil {
		return err
	}
	payload, err := json.Marshal(resultToCached(result))
	if err != nil {
		return err
	}
	return d.cache.Set(ctx, d.keyPrefix+key.Value, payload, ttl)
}

type cachedRoadRoute struct {
	Version       int       `json:"v"`
	Status        string    `json:"status"`
	DistanceKm    *float64  `json:"distanceKm,omitempty"`
	DurationHours *float64  `json:"durationHours,omitempty"`
	Geometry      []float64 `json:"geometry,omitempty"`
	Source        string    `json:"source,omitempty"`
	Profile       string    `json:"profile,omitempty"`
	DataVersion   string    `json:"dataVersion,omitempty"`
	Message       string    `json:"message,omitempty"`
}

func resultToCached(res *traderouter.RoadRouteResult) cachedRoadRoute {
	var flat []float64
	if res.Geometry != nil {
		flat = make([]float64, len(res.Geometry)*2)
		for i, c := range res.Geometry {
			flat[2*i] = c.Longitude
			flat[2*i+1] = c.Latitude
		}
	}
	return cachedRoadRoute{
		Version:       payloadVersion,
		Status:        res.Status.String(),
		DistanceKm:    res.DistanceKm,
		DurationHours: res.DurationHours,
		Geometry:      flat,
		Source:        res.Source,
		Profile:       res.Profile,
		DataVersion:   res.DataVersion,
		Message:       res.Message,
	}
}

func cachedToResult(entry *cachedRoadRoute, key RoadRouteCacheKey) (*traderouter.RoadRouteResult, error) {
	status, ok := parseRoadRouteStatus(entry.Status)
	if !ok || strings.TrimSpace(entry.Source) == "" || len(entry.Geometry)%2 != 0 {
		return nil, fmt.Errorf("%w: The cached road route for '%s' is incomplete.",
			traderouter.ErrInvalidData, key.Value)
	}
	var geom []traderouter.Coordinate
	if entry.Geometry != nil {
		geom = make([]traderouter.Coordinate, len(entry.Geometry)/2)
		for i := range geom {
			geom[i] = traderouter.Coordinate{
				Longitude: entry.Geometry[2*i],
				Latitude:  entry.Geometry[2*i+1],
			}
		}
	}
	return &traderouter.RoadRouteResult{
		Status:        status,
		DistanceKm:    entry.DistanceKm,
		DurationHours: entry.DurationHours,
		Geometry:      geom,
		Source:        entry.Source,
		Profile:       entry.Profile,
		DataVersion:   entry.DataVersion,
		Message:       entry.Message,
	}, nil
}

func parseRoadRouteStatus(s string) (traderouter.RoadRouteStatus, bool) {
	switch s {
	case "Success":
		return traderouter.RoadRouteSuccess, true
	case "OutsideCoverage":
		return traderouter.RoadRouteOutsideCoverage, true
	case "NoRoute":
		return traderouter.RoadRouteNoRoute, true
	case "Unavailable":
		return traderouter.RoadRouteUnavailable, true
	default:
		return 0, false
	}
}
