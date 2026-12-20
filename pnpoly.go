package traderouter

import "math"

// ContainsPoint reports whether testPoint lies inside the polygon defined by vertices,
// handling polygons that cross the antimeridian.
func ContainsPoint(vertices []Coordinate, testPoint Coordinate) bool {
	nvert := len(vertices)
	if nvert < 3 {
		return false
	}
	if err := testPoint.Validate(); err != nil {
		return false
	}
	longitudes := unwrapLongitudes(vertices)
	minLon, maxLon := longitudes[0], longitudes[0]
	for _, lon := range longitudes[1:] {
		if lon < minLon {
			minLon = lon
		}
		if lon > maxLon {
			maxLon = lon
		}
	}
	centre := (minLon + maxLon) * 0.5
	testX := testPoint.Longitude + 360.0*math.Round((centre-testPoint.Longitude)/360.0)
	testY := testPoint.Latitude
	inside := false

	for i, j := 0, nvert-1; i < nvert; i++ {
		viY := vertices[i].Latitude
		vjY := vertices[j].Latitude
		viX := longitudes[i]
		vjX := longitudes[j]

		if ((viY > testY) != (vjY > testY)) &&
			(testX < (vjX-viX)*(testY-viY)/(vjY-viY)+viX) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// CalculatePlanarArea returns the absolute planar area of the polygon using the shoelace formula.
func CalculatePlanarArea(vertices []Coordinate) float64 {
	n := len(vertices)
	if n < 3 {
		return 0.0
	}
	longitudes := unwrapLongitudes(vertices)
	var area float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		nextLon := longitudes[j]
		if j == 0 {
			nextLon = longitudes[i] + normalizeLongitudeDelta(longitudes[0]-longitudes[i])
		}
		area += longitudes[i]*vertices[j].Latitude - nextLon*vertices[i].Latitude
	}
	return math.Abs(area * 0.5)
}

func normalizeLongitudeDelta(delta float64) float64 {
	if delta >= -180.0 && delta < 180.0 {
		return delta + 0.0
	}
	return math.Mod(math.Mod(delta, 360.0)+540.0, 360.0) - 180.0
}

func unwrapLongitudes(vertices []Coordinate) []float64 {
	result := make([]float64, len(vertices))
	result[0] = vertices[0].Longitude
	for i := 1; i < len(vertices); i++ {
		result[i] = result[i-1] + normalizeLongitudeDelta(vertices[i].Longitude-result[i-1])
	}
	return result
}
