package traderouter

import (
	"math"
	"math/rand"
	"testing"
)

func TestKdTree_Empty_ReturnsNull(t *testing.T) {
	tree, err := NewKDTree[string]([]KDItem[string]{})
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}
	if tree.Count() != 0 {
		t.Fatalf("Count() = %d, want 0", tree.Count())
	}
	_, ok, err := tree.Query(Coordinate{Longitude: 0, Latitude: 0})
	if err != nil {
		t.Fatalf("Query error: %v", err)
	}
	if ok {
		t.Fatalf("expected ok=false for empty KDTree")
	}
}

func TestKdTree_SingleElement_ReturnsThatElement(t *testing.T) {
	pt := Coordinate{Longitude: 10.0, Latitude: 20.0}
	tree, err := NewKDTree([]KDItem[string]{{Point: pt, Value: "Item1"}})
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}
	if tree.Count() != 1 {
		t.Fatalf("Count() = %d, want 1", tree.Count())
	}

	query, ok, err := tree.Query(Coordinate{Longitude: 100.0, Latitude: 20.0})
	if err != nil {
		t.Fatalf("Query error: %v", err)
	}
	if !ok {
		t.Fatalf("expected ok=true for single-element KDTree")
	}
	if query.Value != "Item1" {
		t.Fatalf("query.Value = %q, want \"Item1\"", query.Value)
	}
	if query.Point != pt {
		t.Fatalf("query.Point = %+v, want %+v", query.Point, pt)
	}
}

func TestKdTree_MultiplePoints_FindsExactNearestNeighbor(t *testing.T) {
	points := []KDItem[int]{
		{Point: Coordinate{Longitude: 0, Latitude: 0}, Value: 0},
		{Point: Coordinate{Longitude: 10, Latitude: 10}, Value: 1},
		{Point: Coordinate{Longitude: -10, Latitude: -10}, Value: 2},
		{Point: Coordinate{Longitude: 5, Latitude: 5}, Value: 3},
		{Point: Coordinate{Longitude: -5, Latitude: 5}, Value: 4},
		{Point: Coordinate{Longitude: 20, Latitude: -20}, Value: 5},
	}

	tree, err := NewKDTree(points)
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}
	if tree.Count() != len(points) {
		t.Fatalf("Count() = %d, want %d", tree.Count(), len(points))
	}

	// Closest to (4.9, 5.1) is (5, 5) => id 3
	res, ok, err := tree.Query(Coordinate{Longitude: 4.9, Latitude: 5.1})
	if err != nil || !ok {
		t.Fatalf("Query(4.9, 5.1) failed: ok=%v err=%v", ok, err)
	}
	if res.Value != 3 {
		t.Fatalf("Query(4.9, 5.1).Value = %d, want 3", res.Value)
	}

	// Closest to (-9.0, -9.5) is (-10, -10) => id 2
	res2, ok, err := tree.Query(Coordinate{Longitude: -9.0, Latitude: -9.5})
	if err != nil || !ok {
		t.Fatalf("Query(-9.0, -9.5) failed: ok=%v err=%v", ok, err)
	}
	if res2.Value != 2 {
		t.Fatalf("Query(-9.0, -9.5).Value = %d, want 2", res2.Value)
	}
}

func TestKdTree_RandomCoordinates_MatchesLinearBruteForceSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	items := make([]KDItem[int], 500)
	for i := 0; i < 500; i++ {
		lon := (rng.Float64() * 360.0) - 180.0
		lat := (rng.Float64() * 180.0) - 90.0
		items[i] = KDItem[int]{Point: Coordinate{Longitude: lon, Latitude: lat}, Value: i}
	}

	tree, err := NewKDTree(items)
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}

	for q := 0; q < 50; q++ {
		qLon := (rng.Float64() * 360.0) - 180.0
		qLat := (rng.Float64() * 180.0) - 90.0
		qCoord := Coordinate{Longitude: qLon, Latitude: qLat}

		// Brute force
		bestDistSq := math.Inf(1)
		for i := 0; i < len(items); i++ {
			dSq, err := UnitSphereDistanceSquared(qCoord, items[i].Point)
			if err != nil {
				t.Fatalf("UnitSphereDistanceSquared error: %v", err)
			}
			if dSq < bestDistSq {
				bestDistSq = dSq
			}
		}

		treeResult, ok, err := tree.Query(qCoord)
		if err != nil || !ok {
			t.Fatalf("Query failed: ok=%v err=%v", ok, err)
		}

		// The distance to tree result point should be identical to best distance
		treeDistSq, err := UnitSphereDistanceSquared(qCoord, treeResult.Point)
		if err != nil {
			t.Fatalf("UnitSphereDistanceSquared error: %v", err)
		}
		almostEqual(t, treeDistSq, bestDistSq, 1e-9, "KDTree nearest distance squared")
	}
}

func TestKdTree_Antimeridian_SelectsAcrossDateLineNeighbor(t *testing.T) {
	acrossDateLine := Coordinate{Longitude: 179.8, Latitude: 0}
	geographicallyFarther := Coordinate{Longitude: -160, Latitude: 0}
	tree, err := NewKDTree([]KDItem[string]{
		{Point: acrossDateLine, Value: "across"},
		{Point: geographicallyFarther, Value: "farther"},
	})
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}

	res, ok, err := tree.Query(Coordinate{Longitude: -179.9, Latitude: 0})
	if err != nil || !ok {
		t.Fatalf("Query failed: ok=%v err=%v", ok, err)
	}
	if res.Value != "across" {
		t.Fatalf("Query(-179.9, 0).Value = %q, want \"across\"", res.Value)
	}
}

func TestKdTree_NearPole_MatchesSphericalNearestNeighbor(t *testing.T) {
	closeAcrossLongitude := Coordinate{Longitude: 90, Latitude: 86}
	fartherDownMeridian := Coordinate{Longitude: 0, Latitude: 70}
	tree, err := NewKDTree([]KDItem[string]{
		{Point: closeAcrossLongitude, Value: "polar"},
		{Point: fartherDownMeridian, Value: "southern"},
	})
	if err != nil {
		t.Fatalf("NewKDTree error: %v", err)
	}

	res, ok, err := tree.Query(Coordinate{Longitude: 0, Latitude: 85})
	if err != nil || !ok {
		t.Fatalf("Query failed: ok=%v err=%v", ok, err)
	}
	if res.Value != "polar" {
		t.Fatalf("Query(0, 85).Value = %q, want \"polar\"", res.Value)
	}
}
