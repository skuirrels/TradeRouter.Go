package caching

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

func TestMemoryByteCache_SetRemovesExpiredEntriesThatAreNeverReadAgain(t *testing.T) {
	ctx := context.Background()
	cache := NewMemoryByteCache()
	for i := range 1000 {
		if err := cache.Set(ctx, strconv.Itoa(i), []byte("x"), time.Nanosecond); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(time.Millisecond)
	if err := cache.Set(ctx, "live", []byte("y"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if len(cache.entries) != 1 || len(cache.expiry) != 1 {
		t.Fatalf("entries = %d, expiry = %d, want only the live entry", len(cache.entries), len(cache.expiry))
	}
	if got, err := cache.Get(ctx, "live"); err != nil || string(got) != "y" {
		t.Fatalf("live entry = %q, %v", got, err)
	}
}

func TestMemoryByteCache_LimitEvictsTheEntryClosestToExpiry(t *testing.T) {
	ctx := context.Background()
	cache, err := NewMemoryByteCacheWithLimit(2)
	if err != nil {
		t.Fatal(err)
	}
	set := func(key, value string, ttl time.Duration) {
		t.Helper()
		if err := cache.Set(ctx, key, []byte(value), ttl); err != nil {
			t.Fatal(err)
		}
	}
	set("long", "1", 3*time.Hour)
	set("short", "1", time.Hour)
	set("short", "2", 2*time.Hour) // Replacing a key must not evict another.
	if got, _ := cache.Get(ctx, "long"); string(got) != "1" {
		t.Fatalf("replacing a key evicted another entry: long = %q", got)
	}
	set("new", "1", 4*time.Hour)
	for key, want := range map[string]string{"long": "1", "short": "", "new": "1"} {
		if got, _ := cache.Get(ctx, key); string(got) != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, err := NewMemoryByteCacheWithLimit(0); !errors.Is(err, traderouter.ErrInvalidArgument) {
		t.Fatalf("limit 0 error = %v, want ErrInvalidArgument", err)
	}
}
