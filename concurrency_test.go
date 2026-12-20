package traderouter

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type b1CoordPair struct {
	origin Coordinate
	dest   Coordinate
}

var b1RoutePairs = []b1CoordPair{
	{Coordinate{Longitude: 5.333333, Latitude: 43.333333}, Coordinate{Longitude: 18.366667, Latitude: -33.916667}},
	{Coordinate{Longitude: 121.47, Latitude: 31.23}, Coordinate{Longitude: 4.48, Latitude: 51.92}},
	{Coordinate{Longitude: 139.64, Latitude: 35.44}, Coordinate{Longitude: -118.24, Latitude: 33.74}},
	{Coordinate{Longitude: 52.99, Latitude: 25.01}, Coordinate{Longitude: -61.87, Latitude: 17.15}},
	{Coordinate{Longitude: -74.0, Latitude: 40.7}, Coordinate{Longitude: 0.0, Latitude: 51.5}},
}

func b1Fingerprint(route *Feature) string {
	var passages []string
	if route.Properties.TraversedPassages != nil {
		passages = *route.Properties.TraversedPassages
	}
	return strconv.FormatFloat(route.Properties.Length, 'g', -1, 64) + "|" +
		strconv.FormatFloat(route.Properties.DurationHours, 'g', -1, 64) + "|" +
		strconv.Itoa(len(route.Geometry.Positions())) + "|" +
		strings.Join(passages, ",")
}

const b1FixedRoadDistanceKm = 42.0

type b1FixedRoadProvider struct {
	calls atomic.Int32
}

func (p *b1FixedRoadProvider) Calls() int {
	return int(p.calls.Load())
}

func (p *b1FixedRoadProvider) Route(_ context.Context, _ RoadRouteRequest) (*RoadRouteResult, error) {
	p.calls.Add(1)
	runtime.Gosched()
	return &RoadRouteResult{
		Status:        RoadRouteSuccess,
		DistanceKm:    f64Ptr(b1FixedRoadDistanceKm),
		DurationHours: f64Ptr(0.7),
		Source:        "fixed",
	}, nil
}

func b1ParallelFor(n int, fn func(i int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > n {
		workers = n
	}
	var idx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				i := int(idx.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

func TestConcurrentRouting_ParallelQueries_ShouldAllSucceedConsistently(t *testing.T) {
	var mu sync.Mutex
	var errs []error
	lengths := make([]float64, 0, 100)

	b1ParallelFor(100, func(i int) {
		pair := b1RoutePairs[i%len(b1RoutePairs)]
		opts := NewOptions()
		opts.AppendOriginDestination = true
		route, err := Calculate(pair.origin, pair.dest, opts)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			errs = append(errs, err)
			return
		}
		lengths = append(lengths, route.Properties.Length)
	})

	if len(errs) != 0 {
		t.Fatalf("expected no errors, got %d (first: %v)", len(errs), errs[0])
	}
	if len(lengths) != 100 {
		t.Fatalf("expected 100 lengths, got %d", len(lengths))
	}
	for _, length := range lengths {
		if length <= 1000.0 {
			t.Fatalf("expected length > 1000.0, got %v", length)
		}
	}
}

func TestConcurrentRouting_MatchesSequentialResultsExactly(t *testing.T) {
	for _, algorithm := range []string{"dijkstra", "astar"} {
		t.Run(algorithm, func(t *testing.T) {
			options := NewOptions()
			options.Algorithm = algorithm
			options.AddRestrictions(PassageSuez)
			options.ReturnPassages = true

			expected := make([]string, len(b1RoutePairs))
			for i, p := range b1RoutePairs {
				route, err := Calculate(p.origin, p.dest, options)
				if err != nil {
					t.Fatalf("sequential Calculate(%d) error: %v", i, err)
				}
				expected[i] = b1Fingerprint(route)
			}

			actual := make([]string, 200)
			errs := make([]error, 200)
			b1ParallelFor(len(actual), func(i int) {
				pair := b1RoutePairs[i%len(b1RoutePairs)]
				route, err := Calculate(pair.origin, pair.dest, options)
				if err != nil {
					errs[i] = err
					return
				}
				actual[i] = b1Fingerprint(route)
			})

			for i := 0; i < len(actual); i++ {
				if errs[i] != nil {
					t.Fatalf("parallel query %d returned error: %v", i, errs[i])
				}
				want := expected[i%len(b1RoutePairs)]
				if actual[i] != want {
					t.Fatalf("parallel query %d must match its sequential result: got %q, want %q", i, actual[i], want)
				}
			}
		})
	}
}

func TestConcurrentRouting_InterleavedGraphSizesOnSharedThreadsStayCorrect(t *testing.T) {
	// Per-thread/pooled search buffers are sized for the largest graph seen; a small graph must not read stale entries.
	smallGraph := NewMaritimeGraph()
	for lon := 0; lon < 4; lon++ {
		if err := smallGraph.AddEdge(
			Coordinate{Longitude: float64(lon), Latitude: 0},
			Coordinate{Longitude: float64(lon + 1), Latitude: 0},
			nil,
			"",
		); err != nil {
			t.Fatal(err)
		}
	}
	if err := smallGraph.BuildIndex(); err != nil {
		t.Fatal(err)
	}
	emptyPorts, err := NewPortDatabase(nil)
	if err != nil {
		t.Fatal(err)
	}
	smallEngine, err := NewEngine(smallGraph, emptyPorts)
	if err != nil {
		t.Fatal(err)
	}

	smallRoute, err := smallEngine.CalculateRoute(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 4, Latitude: 0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	expectedSmall := smallRoute.Properties.Length

	largeRoute, err := Calculate(b1RoutePairs[0].origin, b1RoutePairs[0].dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	expectedLarge := largeRoute.Properties.Length

	var mu sync.Mutex
	var mismatches []string

	b1ParallelFor(200, func(i int) {
		if i%2 == 0 {
			r, err := smallEngine.CalculateRoute(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 4, Latitude: 0}, nil)
			if err != nil {
				mu.Lock()
				mismatches = append(mismatches, fmt.Sprintf("small graph query %d error: %v", i, err))
				mu.Unlock()
				return
			}
			if r.Properties.Length != expectedSmall {
				mu.Lock()
				mismatches = append(mismatches, fmt.Sprintf("small graph query %d returned %v", i, r.Properties.Length))
				mu.Unlock()
			}
		} else {
			r, err := Calculate(b1RoutePairs[0].origin, b1RoutePairs[0].dest, nil)
			if err != nil {
				mu.Lock()
				mismatches = append(mismatches, fmt.Sprintf("large graph query %d error: %v", i, err))
				mu.Unlock()
				return
			}
			if r.Properties.Length != expectedLarge {
				mu.Lock()
				mismatches = append(mismatches, fmt.Sprintf("large graph query %d returned %v", i, r.Properties.Length))
				mu.Unlock()
			}
		}
	})

	if len(mismatches) != 0 {
		t.Fatalf("expected no mismatches, got %v", mismatches)
	}
	wantDist, err := DistanceKm(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 4, Latitude: 0})
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, expectedSmall, wantDist, 1e-6, "small graph length")
}

func TestConcurrentFirstUse_BuildsLazyGraphAndPortsOnce(t *testing.T) {
	var graphBuilds atomic.Int32
	var portBuilds atomic.Int32

	engine, err := NewLazyEngine(
		func() (*MaritimeGraph, error) {
			graphBuilds.Add(1)
			graph := NewMaritimeGraph()
			if err := graph.AddEdge(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 1, Latitude: 0}, nil, ""); err != nil {
				return nil, err
			}
			if err := graph.BuildIndex(); err != nil {
				return nil, err
			}
			return graph, nil
		},
		func() (*PortDatabase, error) {
			portBuilds.Add(1)
			return NewPortDatabase(nil)
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	participants := runtime.GOMAXPROCS(0)
	if participants > 8 {
		participants = 8
	}
	if participants < 1 {
		participants = 1
	}

	var ready sync.WaitGroup
	ready.Add(participants)
	start := make(chan struct{})
	var done sync.WaitGroup
	done.Add(participants)
	errs := make([]error, participants)

	for i := 0; i < participants; i++ {
		i := i
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			opts := NewOptions()
			opts.IncludePorts = true
			_, errs[i] = engine.CalculateRoute(Coordinate{Longitude: 0, Latitude: 0}, Coordinate{Longitude: 1, Latitude: 0}, opts)
		}()
	}

	ready.Wait()
	close(start)
	done.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("participant %d error: %v", i, err)
		}
	}
	if graphBuilds.Load() != 1 {
		t.Fatalf("graphBuilds = %d, want 1", graphBuilds.Load())
	}
	if portBuilds.Load() != 1 {
		t.Fatalf("portBuilds = %d, want 1", portBuilds.Load())
	}
}

func TestConcurrentMovements_MatchSequentialResults(t *testing.T) {
	const legsText = "Pickup GBLGW to Port GBFXT Road\n" +
		"Port GBFXT to Port SGSIN Sea"

	expected, err := CalculateMovementText(legsText, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("sequential CalculateMovementText error: %v", err)
	}
	provider := &b1FixedRoadProvider{}

	type outcome struct {
		usesProvider bool
		result       *MovementResult
		err          error
	}
	outcomes := make([]outcome, 40)
	var wg sync.WaitGroup
	wg.Add(len(outcomes))

	for i := 0; i < len(outcomes); i++ {
		i := i
		go func() {
			defer wg.Done()
			legs, err := ParseMovement(legsText)
			if err != nil {
				outcomes[i] = outcome{err: err}
				return
			}
			req := NewMovementRequest(legs...)
			usesProvider := i%2 == 1
			if usesProvider {
				req.RoadRouteProvider = provider
			}
			res, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
			outcomes[i] = outcome{usesProvider: usesProvider, result: res, err: err}
		}()
	}
	wg.Wait()

	for i, o := range outcomes {
		if o.err != nil {
			t.Fatalf("movement %d error: %v", i, o.err)
		}
		if o.result.Legs[1].Length() != expected.Legs[1].Length() {
			t.Fatalf("movement %d leg 1 length = %v, want %v", i, o.result.Legs[1].Length(), expected.Legs[1].Length())
		}
		if o.result.Legs[1].DurationHours() != expected.Legs[1].DurationHours() {
			t.Fatalf("movement %d leg 1 duration = %v, want %v", i, o.result.Legs[1].DurationHours(), expected.Legs[1].DurationHours())
		}
		if o.usesProvider {
			if o.result.Legs[0].Length() != b1FixedRoadDistanceKm {
				t.Fatalf("movement %d leg 0 length = %v, want %v", i, o.result.Legs[0].Length(), b1FixedRoadDistanceKm)
			}
		} else {
			if o.result.Legs[0].Length() != expected.Legs[0].Length() {
				t.Fatalf("movement %d leg 0 length = %v, want %v", i, o.result.Legs[0].Length(), expected.Legs[0].Length())
			}
		}
	}
	if provider.Calls() != 20 {
		t.Fatalf("provider.Calls() = %d, want 20 (half of the 40 movements use the provider for their single road leg)", provider.Calls())
	}
}
