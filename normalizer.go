package traderouter

import "math"

// NormalizeLineString unwraps now's longitude relative to prev so consecutive points
// stay within 180 degrees across the antimeridian, including multi-360° offsets.
func NormalizeLineString(prev *Coordinate, now Coordinate) Coordinate {
	if prev == nil {
		return now
	}
	nowX := now.Longitude
	diff := prev.Longitude - nowX
	if diff > 180.0 {
		steps := math.Ceil((diff - 180.0) / 360.0)
		nowX += steps * 360.0
	} else if diff < -180.0 {
		steps := math.Ceil((-diff - 180.0) / 360.0)
		nowX -= steps * 360.0
	}
	return Coordinate{Longitude: nowX, Latitude: now.Latitude}
}

// NormalizeRoute unwraps a sequence of coordinates across the antimeridian.
func NormalizeRoute(route []Coordinate) []Coordinate {
	if len(route) == 0 {
		return nil
	}
	result := make([]Coordinate, len(route))
	var prev *Coordinate
	for i, c := range route {
		n := NormalizeLineString(prev, c)
		result[i] = n
		prev = &result[i]
	}
	return result
}

// ProcessRoute normalizes coordinates along route and optionally extracts traversed passage tags from graph.
func ProcessRoute(route []Coordinate, graph *MaritimeGraph, returnPassages bool) ([]Coordinate, []string) {
	if len(route) == 0 {
		return nil, nil
	}
	ls := make([]Coordinate, len(route))
	var prev *Coordinate
	if !returnPassages {
		for i, now := range route {
			fixed := NormalizeLineString(prev, now)
			ls[i] = fixed
			prev = &ls[i]
		}
		return ls, nil
	}

	var passages []string
	for i, now := range route {
		if i > 0 {
			if p := graph.GetPassageByCoord(route[i-1], now); p != "" {
				passages = append(passages, p)
			}
		}
		fixed := NormalizeLineString(prev, now)
		ls[i] = fixed
		prev = &ls[i]
	}
	return ls, passages
}
