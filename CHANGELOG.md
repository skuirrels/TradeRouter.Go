# Changelog

All notable changes to TradeRouter.Go are recorded here. The project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html), and its first release matches TradeRouter.Net 2.22.0. Major and minor versions match TradeRouter.Net and TradeRouter.Java; patch numbers are independent.

## [2.22.4] - 2026-12-26

### Documentation
- The README and changelog explain how version numbers relate to TradeRouter.Net and TradeRouter.Java: major and minor versions match, and patch numbers are independent. No code or data changed.

## [2.22.3] - 2026-12-26

### Added
- `Feature` and `FeatureCollection` can be read back from GeoJSON with `json.Unmarshal`.

### Fixed
- Country filters compare names in any script. Before, a strict search for "日本" in a custom database could return a port in "中国", because only ASCII letters were compared.
- A GeoJSON position with a missing or null number is an error. It was read as 0.
- Sea-area lists no longer include visits shorter than 1 mm, which rounding could add on a lane running along an area's boundary.
- Messages about UN/LOCODEs with only a postal, fixed-transport or border function name that function, as TradeRouter.Net does, instead of "other".
- When OSRM returns an error page that is not JSON, the message gives the HTTP status.
- OSRM and Google Routes connection errors no longer include the request URL, which held the coordinates and any user name.
- OSRM and Google Routes responses larger than 64 MiB are rejected instead of being read into memory.
- Errors about unreadable data keep their cause, so `errors.Is` and `errors.As` can find it.
- An embedded dataset that is missing, or a network without nodes or edges, is an error instead of loading as empty.

### Performance
- Nearest-port search with a terminal or country filter takes about 12 µs and 3 allocations. It took about 100 µs and 4,000 or more.
- Building a KD-tree from many points on one latitude is no longer quadratic: 20,000 points take about 3 ms instead of 36 ms.

### Upgrade notes
- `NewAreaFeature` rejects a `PortProps` literal with a blank `PortID` or a `Share` that is not above zero, as `NewPortProps` always has.

## [2.22.2] - 2026-12-25

### Fixed
- Returned routes, ports, UN/LOCODE entries, airports, rail hubs, graph edges and plan legs are now independent copies. Before, changing one result could change later ones, and concurrent writes to separate results were a data race.
- A lazy engine whose graph or port factory panics repeats that panic on every call instead of failing later on a nil graph.
- Location codes with surrounding spaces in struct literals now match `Coordinates` overrides.
- `MemoryByteCache` clears expired entries on every write.
- `ToText` rounds like .NET `N0`/`N1`, so 12.5 prints as 12.
- Road estimators built as struct literals work, and the reported model name always matches their current values.
- The README movement example compiles.

### Added
- `NewMemoryByteCacheWithLimit`, an in-memory cache with a maximum number of entries. `NewMemoryByteCache` is still unlimited.

### Upgrade notes
- Database lookups return copies. Compare records by value, not by pointer.
- Changes to `DefaultDistanceDecayEstimator` apply to movement requests created afterwards, not to existing ones.

## [2.22.1] - 2026-12-20

### Added
- Ported all 37 TradeRouter.Net xUnit test suites 1:1 into Go (487 top-level tests, 943 total cases passing under go test -race).

### Fixed
- Made ErrOutOfRange unwrap to ErrInvalidArgument so errors wrapping ErrOutOfRange in companion packages (including caching) satisfy errors.Is(err, ErrInvalidArgument).
- Checked non-HTTP/HTTPS schemes before empty host in road-provider base URI validation so URIs such as file:///tmp/osrm report the expected scheme error.

## [2.22.0] - 2026-12-20

- Initial Go port of TradeRouter.Net 2.22.0.
