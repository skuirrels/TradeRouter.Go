# TradeRouter.Go

[![Go Reference](https://pkg.go.dev/badge/github.com/skuirrels/TradeRouter.Go/v2.svg)](https://pkg.go.dev/github.com/skuirrels/TradeRouter.Go/v2)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go)](https://go.dev)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)
[![Dependencies: none](https://img.shields.io/badge/dependencies-none-brightgreen)](go.mod)

A zero-dependency, high-performance Go port of [TradeRouter.Net](https://github.com/skuirrels/TradeRouter.Net) for shortest sea routes, North American freight rail routes, air great-circle legs, road routing (estimators, OSRM, Google Routes), and complete multi-leg freight movements with emissions and modelled transit times.

All geographic datasets are compressed and embedded directly via `go:embed` in `internal/data`, so there is nothing to download, configure, or host for maritime, rail, air, and road-estimate routing. Results return RFC 7946 GeoJSON (`LineString`, or `MultiLineString` when crossing the antimeridian) and an aligned text summary via `MovementResult.ToText()`.

## Installation

```bash
go get github.com/skuirrels/TradeRouter.Go/v2
```

Requires Go 1.24 or later. The module has zero external dependencies.

### Versioning

The major and minor version match [TradeRouter.Net](https://github.com/skuirrels/TradeRouter.Net) and [TradeRouter.Java](https://github.com/skuirrels/TradeRouter.Java): every 2.22.x release has the same routing features and datasets. Patch numbers are independent, because each port releases its own fixes, so Go 2.22.3 and .NET 2.22.0 belong together. See the [changelog](CHANGELOG.md) for what each Go release changed.

## Quick start

### Sea route between coordinates or port codes

```go
package main

import (
	"fmt"
	"log"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

func main() {
	opts := traderouter.NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnPassages = true
	opts.ReturnSeaAreas = true

	// By UN/LOCODE port code (supports embedded port-code aliases):
	route, err := traderouter.CalculateByCode("FRMRS", "ZACPT", opts)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%.1f %s, %.1f h\n",
		route.Properties.Length,
		route.Properties.Units,
		route.Properties.DurationHours)

	// Or by raw coordinates:
	origin := traderouter.Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	dest := traderouter.Coordinate{Longitude: 18.366667, Latitude: -33.916667}
	byCoord, err := traderouter.Calculate(origin, dest, opts)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d positions, passages=%v\n",
		len(byCoord.Geometry.Positions()),
		*byCoord.Properties.TraversedPassages)
}
```

### Passage restrictions & Arctic passages

`PassageNorthwest` is closed by default. Restrict any of the 15 recognized passages (`PassageSuez`, `PassagePanama`, `PassageGibraltar`, `PassageOrmuz`, `PassageBabalmandab`, `PassageMalacca`, `PassageSunda`, `PassageChili`, `PassageSouthAfrica`, `PassageBering`, `PassageBosporus`, `PassageDardanelles`, `PassageVolgaDon`, `PassageKiel`, `PassageNorthwest`) or open the Northwest Passage with `AllowNorthwest`:

```go
opts := traderouter.NewOptions()
opts.AddRestrictions(traderouter.PassageSuez)
opts.ReturnPassages = true
viaPanama, err := traderouter.CalculateByCode("NLRTM", "JPYOK", opts)

opts.AllowNorthwest = true
viaArctic, err := traderouter.CalculateByCode("NLRTM", "JPYOK", opts)
```

### Multi-leg movements

Build movements with the immutable fluent builder `PlanFrom` (or parse text lines with `ParseMovement` / `CalculateMovementText`):

```go
plan := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
	PickupTo(traderouter.PortWaypoint("GBFXT"), traderouter.ModeRoad).
	ThenTo(traderouter.PortWaypoint("SGSIN"), traderouter.ModeSea).
	ThenTo(traderouter.PortWaypoint("AUMEL"), traderouter.ModeSea).
	DeliverTo(traderouter.PlaceWaypoint("AUMRS"), traderouter.ModeRoad)

tonnes := 12.0
teu := 2.0
opts := traderouter.NewOptions()
opts.ReturnPassages = true

result, err := traderouter.CalculateMovementPlan(plan, nil, opts, nil, &tonnes, &teu)
if err != nil {
	log.Fatal(err)
}
fmt.Println(result.ToText(true))
```

`MovementResult` includes:
- Per-leg and total distances, distance basis/source/warnings, GeoJSON `FeatureCollection`, and choke points.
- Modelled minimum transit time (travel + sea corridor allowance + port handling + connections / rail interchanges & border crossings).
- GLEC v3.3 default CO₂e factors (with `GlecV32Defaults()` available as an opt-in preset).

### North American freight rail

Rail legs use the embedded BTS North American Rail Network (`rail-narn.json.gz`) and US TOFC/COFC intermodal hubs (`rail-hubs.json`), modelling Class I interchange and border-crossing allowances:

```go
req := traderouter.NewMovementRequest(&traderouter.MovementLeg{
	From: traderouter.LocationFromCoordinate(traderouter.Coordinate{Longitude: -118.2437, Latitude: 34.0522}, "Los Angeles"),
	To:   traderouter.LocationFromCoordinate(traderouter.Coordinate{Longitude: -87.6298, Latitude: 41.8781}, "Chicago"),
	Mode: traderouter.ModeRail,
})
res, err := traderouter.CalculateMovement(req)
```

### Road routing providers & caching

By default road legs use the built-in circuity/distance-decay estimator. Live road routing works through `CalculateMovementContext`:

- **OSRM**: `traderouter.NewOSRMRoadRouteProvider(httpClient, baseURL, "driving", dataVersion, maxSnapDistanceMeters)`
- **Google Routes API**: `traderouter.NewGoogleRoutesRoadRouteProvider(httpClient, apiKey, "DRIVE", maxSnapDistanceMeters, "")`

The companion package `github.com/skuirrels/TradeRouter.Go/v2/caching` wraps any `RoadRouteProvider` with an in-memory or distributed byte cache (`RoadRouteCache`, `MemoryByteCache`, `DistributedRoadRouteCache`, `CachingRoadRouteProvider`), using wire-compatible v1 JSON payloads.

### Key `Options` fields

Always start from `traderouter.NewOptions()` so explicit zero values are distinguished from unset fields.

| Field | Default | Purpose |
|---|---|---|
| `Units` | `UnitKm` | Output unit (`UnitKm`, `UnitMeters`, `UnitMiles`, `UnitNauticalMiles`, etc.). |
| `SpeedKnots` | `16.0` | Vessel speed in knots used for sea leg durations. |
| `AppendOriginDestination` | `false` | Prepend/append caller coordinates to the snapped maritime path. |
| `Restrictions` | empty map | Lower-case passage identifiers to exclude from search. |
| `AllowNorthwest` | `false` | Permit edges tagged `northwest` (Northwest Passage). |
| `IncludePorts` | `false` | Resolve and attach origin/destination port records via `PortParameters`. |
| `PortParameters` | `nil` | Filtering (`OnlyTerminals`, country filters, weighted `AreaFeature` polygons). |
| `ReturnPassages` | `false` | Populate `traversed_passages`. |
| `ReturnSeaAreas` | `false` | Populate `traversed_sea_areas` (43 Natural Earth 1:50m named seas/gulfs/oceans). |
| `Algorithm` | `"dijkstra"` | `"dijkstra"` (bidirectional) or `"astar"` (admissible unit-vector geodesic heuristic). |
| `NetworkAccessWarningKm` | `50.0` | Threshold for emitting `distance_warning` when an endpoint snaps far from the network. |

## Performance

Measured on Apple M4 Pro (`darwin/arm64`, Go 1.27.5, `go test -run='^$' -bench=. -benchmem -count=3 ./...`; median of 3 runs), alongside reference `.NET 10` Release numbers from `TradeRouter.Net/README.md` on the same machine:

| Scenario | Go (mean) | Go (alloc / op) | .NET 10 (mean) | .NET 10 (alloc) |
|---|---:|---:|---:|---:|
| Marseille to Cape Town, bidirectional Dijkstra | `95.1 µs` | `3.5 KB` (`7` allocs) | `86 µs` | `7.7 KB` |
| Marseille to Cape Town, A* | **`56.5 µs`** | `3.6 KB` (`7` allocs) | `67 µs` | `7.7 KB` |
| Shanghai to Rotterdam, bidirectional Dijkstra | `333.1 µs` | `8.6 KB` (`7` allocs) | `330–338 µs` | `18.7–28.1 KB` |
| Shanghai to Rotterdam, A* | **`198.4 µs`** | `8.4 KB` (`7` allocs) | `298 µs` | `18.7 KB` |
| Shanghai to Rotterdam, Dijkstra + `ReturnSeaAreas` | **`638.2 µs`** | `9.5 KB` (`9` allocs) | `775 µs` | `43.0 KB` |
| Paris to Tokyo with port resolution | **`384.6 µs`** | `8.9 KB` (`26` allocs) | `441 µs` | `17.0 KB` |
| Nearest-port KD-tree lookup | `67.9 ns` | `112 B` (`1` alloc) | `31 ns` | `0 B` |
| Nearest terminal in one country | `11.6 µs` | `144 B` (`3` allocs) | — | — |
| 4-leg Melbourne movement | `326.4 µs` | `24.8 KB` (`225` allocs) | — | — |
| Los Angeles to Chicago rail | `3.32 ms` | `79.6 KB` (`58` allocs) | — | — |
| Cold start (maritime graph + port database) | **`14.9 ms`** | `16.1 MB` | `~75 ms` | — |
| Parallel Dijkstra, Marseille–Cape Town (14 cores) | **`8.4 µs`** (~119k req/s) | `3.5 KB` (`7` allocs) | — | — |

Key design choices behind these numbers:
- Forward and reverse CSR graphs with generation-stamped `sync.Pool` scratch buffers and a boxing-free 4-ary min-heap (`minHeap4`).
- Precomputed unit-sphere vectors on `MaritimeGraph` driving an admissible A* heuristic (`max(hScale*d, alpha*d - slack)`) that overcomes `marnet.json.gz`'s 0.1 km quantization of sub-50m edges.
- Non-generic, iterative, pre-order DFS spherical KD-tree with compact 32-byte geometry nodes. The tree search does not allocate; port lookups allocate only the copy they return.
- Zero-reflection streaming JSON scanner (`jsonScan`) for compressed embedded datasets.
- Pooled `seaAreaWalk` scratch buffers and zero-map interval merging for sea-area traversals.

## Repository layout

```
TradeRouter.Go/
  go.mod                      module github.com/skuirrels/TradeRouter.Go/v2 (zero external deps)
  AGENTS.md                   engineering principles
  LICENSE                     Apache-2.0
  DATA_PROVENANCE.md          embedded dataset sources, hashes, and transformations
  THIRD-PARTY-NOTICES.md      third-party data licences and attribution
  internal/data/              12 embedded gzip/json datasets (marnet, ports, unlocode, rail, sea areas)
  *.go                        root package traderouter (graph, KD-tree, routing, movements, providers, GeoJSON, sea areas)
  caching/                    companion road-route caching package
  cmd/traderouter-sample/     runnable CLI covering all 18 library examples
  scripts/
    check-no-hardcoded-sample-routes.sh   guard against hard-coded sample routes
```

## Building, testing, benchmarking, and sample CLI

```bash
go vet ./...
go test -race ./...
go test -run='^$' -bench=. -benchmem -count=3 ./...
./scripts/check-no-hardcoded-sample-routes.sh
go run ./cmd/traderouter-sample
```

Optional environment variables for live examples 14–18 in `cmd/traderouter-sample`:
- `TRADEROUTER_OSRM_URL` (e.g. `http://127.0.0.1:5000`)
- `TRADEROUTER_GOOGLE_MAPS_API_KEY` (Google Maps Platform key with Routes API enabled)

To run the opt-in live Google Routes + caching integration test when `TRADEROUTER_GOOGLE_MAPS_API_KEY` is set:

```bash
go test -tags=live -v ./caching
```

## Data provenance and licence

Code is licensed under the [Apache License 2.0](LICENSE). Embedded third-party datasets retain their upstream terms (including EUPL-1.2 for Eurostat-derived Marnet lanes, CC BY 4.0 for UN/LOCODE and GeoNames, CC0 1.0 for Wikidata, and public domain for Natural Earth, BTS NARN/hubs, WPI, and OurAirports). See [DATA_PROVENANCE.md](DATA_PROVENANCE.md) and [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) for full details and SHA-256 checksums.
