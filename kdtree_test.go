package traderouter

import (
	"math"
	"math/rand"
	"testing"
)

func TestKDTreeEmptyAndSingle(t *testing.T) {
	empty, err := NewKDTree[string](nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Count() != 0 {
		t.Fatalf("expected 0, got %d", empty.Count())
	}
	if _, ok, err := empty.Query(Coordinate{0, 0}); err != nil || ok {
		t.Fatalf("expected not found, got ok=%v err=%v", ok, err)
	}

	pt := Coordinate{10.0, 20.0}
	single, err := NewKDTree([]KDItem[string]{{Point: pt, Value: "Item1"}})
	if err != nil {
		t.Fatal(err)
	}
	item, ok, err := single.Query(Coordinate{100.0, 20.0})
	if err != nil || !ok || item.Value != "Item1" || item.Point != pt {
		t.Fatalf("unexpected single query result: %+v ok=%v err=%v", item, ok, err)
	}
}

func TestKDTreeMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	items := make([]KDItem[int], 500)
	for i := range items {
		items[i] = KDItem[int]{
			Point: Coordinate{Longitude: rng.Float64()*360.0 - 180.0, Latitude: rng.Float64()*180.0 - 90.0},
			Value: i,
		}
	}
	tree, err := NewKDTree(items)
	if err != nil {
		t.Fatal(err)
	}

	for q := 0; q < 50; q++ {
		qCoord := Coordinate{Longitude: rng.Float64()*360.0 - 180.0, Latitude: rng.Float64()*180.0 - 90.0}
		bestDistSq := math.Inf(1)
		for _, it := range items {
			dSq, _ := UnitSphereDistanceSquared(qCoord, it.Point)
			if dSq < bestDistSq {
				bestDistSq = dSq
			}
		}
		got, ok, err := tree.Query(qCoord)
		if err != nil || !ok {
			t.Fatalf("query failed: ok=%v err=%v", ok, err)
		}
		gotDistSq, _ := UnitSphereDistanceSquared(qCoord, got.Point)
		almostEqual(t, gotDistSq, bestDistSq, 1e-9, "KDTree nearest distance")
	}
}

func TestKDTreeAntimeridianAndPole(t *testing.T) {
	tree1, err := NewKDTree([]KDItem[string]{
		{Point: Coordinate{179.8, 0}, Value: "across"},
		{Point: Coordinate{-160, 0}, Value: "farther"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item, ok, _ := tree1.Query(Coordinate{-179.9, 0}); !ok || item.Value != "across" {
		t.Fatalf("antimeridian failed: got %+v ok=%v", item, ok)
	}

	tree2, err := NewKDTree([]KDItem[string]{
		{Point: Coordinate{90, 86}, Value: "polar"},
		{Point: Coordinate{0, 70}, Value: "southern"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item, ok, _ := tree2.Query(Coordinate{0, 85}); !ok || item.Value != "polar" {
		t.Fatalf("polar failed: got %+v ok=%v", item, ok)
	}
}
