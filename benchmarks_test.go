package traderouter

import "testing"

var (
	benchMarseille = Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	benchCapeTown  = Coordinate{Longitude: 18.366667, Latitude: -33.916667}
	benchShanghai  = Coordinate{Longitude: 121.47, Latitude: 31.23}
	benchRotterdam = Coordinate{Longitude: 4.48, Latitude: 51.92}
	benchParis     = Coordinate{Longitude: 2.333333, Latitude: 48.866667}
	benchTokyo     = Coordinate{Longitude: 139.679174, Latitude: 35.778467}
	benchLA        = Coordinate{Longitude: -118.2437, Latitude: 34.0522}
	benchChicago   = Coordinate{Longitude: -87.6298, Latitude: 41.8781}

	benchSinkFeature  *Feature
	benchSinkPort     *Port
	benchSinkMovement *MovementResult
)

func warmupBenchEngine(b *testing.B) {
	b.Helper()
	if _, err := Calculate(benchMarseille, benchCapeTown, nil); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkDijkstra_MarseilleToCapeTown(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.Algorithm = "dijkstra"
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchMarseille, benchCapeTown, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkAStar_MarseilleToCapeTown(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.Algorithm = "astar"
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchMarseille, benchCapeTown, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkDijkstra_ShanghaiToRotterdam(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.Algorithm = "dijkstra"
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchShanghai, benchRotterdam, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkAStar_ShanghaiToRotterdam(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.Algorithm = "astar"
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchShanghai, benchRotterdam, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkDijkstra_ShanghaiToRotterdam_WithSeaAreas(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.Algorithm = "dijkstra"
	opts.ReturnSeaAreas = true
	// Warm up sea-area index
	if _, err := Calculate(benchShanghai, benchRotterdam, opts); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchShanghai, benchRotterdam, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkRouting_WithPorts_ParisToTokyo(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.IncludePorts = true
	b.ResetTimer()
	for b.Loop() {
		f, err := Calculate(benchParis, benchTokyo, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkFeature = f
	}
}

func BenchmarkKDTree_QueryNearestPort(b *testing.B) {
	warmupBenchEngine(b)
	ports, err := DefaultEngine().Ports()
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		p, err := ports.FindNearestPort(benchParis)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkPort = p
	}
}

func BenchmarkMovement_FourLegMelbourne(b *testing.B) {
	warmupBenchEngine(b)
	plan := PlanFrom(PlaceWaypoint("GBLGW")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea).
		DeliverTo(PlaceWaypoint("AUMRS"), ModeRoad)
	tonnes := 12.0
	teu := 2.0
	opts := NewOptions()
	opts.ReturnPassages = true
	if _, err := CalculateMovementPlan(plan, nil, opts, nil, &tonnes, &teu); err != nil {
		b.Fatal(err)
	}
	legs := plan.Legs()
	b.ResetTimer()
	for b.Loop() {
		req := NewMovementRequest(legs...)
		req.SeaOptions = opts
		req.CargoTonnes = &tonnes
		req.CargoTeu = &teu
		res, err := CalculateMovement(req)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkMovement = res
	}
}

func BenchmarkRail_LosAngelesToChicago(b *testing.B) {
	warmupBenchEngine(b)
	req := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(benchLA, "Los Angeles"),
		To:   LocationFromCoordinate(benchChicago, "Chicago"),
		Mode: ModeRail,
	})
	if _, err := CalculateMovement(req); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		res, err := CalculateMovement(req)
		if err != nil {
			b.Fatal(err)
		}
		benchSinkMovement = res
	}
}

func BenchmarkColdStart_MaritimeAndPorts(b *testing.B) {
	for b.Loop() {
		g, err := LoadMaritimeGraph()
		if err != nil {
			b.Fatal(err)
		}
		p, err := LoadPortDatabase()
		if err != nil {
			b.Fatal(err)
		}
		if g.NodeCount() == 0 || p.Count() == 0 {
			b.Fatal("empty dataset")
		}
	}
}

func BenchmarkParallel_Dijkstra_MarseilleToCapeTown(b *testing.B) {
	warmupBenchEngine(b)
	opts := NewOptions()
	opts.AppendOriginDestination = true
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := Calculate(benchMarseille, benchCapeTown, opts); err != nil {
				b.Fatal(err)
			}
		}
	})
}
