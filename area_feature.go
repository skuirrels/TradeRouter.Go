package traderouter

import (
	"math"
	"strings"
)

// AreaFeature represents a geographic polygon associated with preferred maritime ports and share weights.
type AreaFeature struct {
	name           string
	coordinates    []Coordinate
	preferredPorts []*PortProps
	area           float64
}

// NewAreaFeature validates and constructs an AreaFeature polygon.
func NewAreaFeature(coords []Coordinate, name string, preferredPorts []*PortProps) (*AreaFeature, error) {
	if strings.TrimSpace(name) == "" {
		return nil, argErrorf("area name cannot be blank")
	}
	if len(coords) < 3 {
		return nil, argErrorf("an area polygon requires at least three vertices")
	}
	copiedCoords := make([]Coordinate, len(coords))
	for i, c := range coords {
		if err := c.Validate(); err != nil {
			return nil, err
		}
		copiedCoords[i] = c
	}
	var copiedPorts []*PortProps
	if len(preferredPorts) > 0 {
		copiedPorts = make([]*PortProps, len(preferredPorts))
		for i, p := range preferredPorts {
			if p == nil {
				return nil, argErrorf("preferred ports cannot contain nil entries")
			}
			if err := p.validate(); err != nil {
				return nil, err
			}
			copiedPorts[i] = p
		}
	}
	return &AreaFeature{
		name:           name,
		coordinates:    copiedCoords,
		preferredPorts: copiedPorts,
		area:           CalculatePlanarArea(copiedCoords),
	}, nil
}

// Name returns the area identifier.
func (a *AreaFeature) Name() string { return a.name }

// Coordinates returns a copy of the polygon vertices.
func (a *AreaFeature) Coordinates() []Coordinate {
	out := make([]Coordinate, len(a.coordinates))
	copy(out, a.coordinates)
	return out
}

// PreferredPorts returns a copy of the configured preferred ports.
func (a *AreaFeature) PreferredPorts() []*PortProps {
	out := make([]*PortProps, len(a.preferredPorts))
	copy(out, a.preferredPorts)
	return out
}

// Area returns the precomputed planar area of the polygon.
func (a *AreaFeature) Area() float64 { return a.area }

// Contains reports whether point lies inside this area polygon.
func (a *AreaFeature) Contains(point Coordinate) bool {
	return ContainsPoint(a.coordinates, point)
}

// DistanceToPoint returns the approximate distance in km from point to the nearest polygon edge.
func (a *AreaFeature) DistanceToPoint(point Coordinate) (float64, error) {
	if len(a.coordinates) == 0 {
		return math.Inf(1), nil
	}
	if err := point.Validate(); err != nil {
		return 0, err
	}
	if a.Contains(point) {
		return 0.0, nil
	}

	cosLat := math.Cos(point.Latitude * degToRad)
	minDistSq := math.Inf(1)
	n := len(a.coordinates)
	for i := 0; i < n; i++ {
		pa := a.coordinates[i]
		pb := a.coordinates[(i+1)%n]
		unwrappedBx := pa.Longitude + normalizeLongitudeDelta(pb.Longitude-pa.Longitude)
		segCentre := (pa.Longitude + unwrappedBx) * 0.5
		mappedPointLon := point.Longitude + 360.0*math.Round((segCentre-point.Longitude)/360.0)

		ax := (pa.Longitude - mappedPointLon) * degToRad * cosLat
		ay := (pa.Latitude - point.Latitude) * degToRad
		bx := (unwrappedBx - mappedPointLon) * degToRad * cosLat
		by := (pb.Latitude - point.Latitude) * degToRad

		dx := bx - ax
		dy := by - ay
		segLenSq := dx*dx + dy*dy
		t := 0.0
		if segLenSq != 0 {
			t = (-ax*dx + -ay*dy) / segLenSq
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
		}
		cx := ax + t*dx
		cy := ay + t*dy
		if dSq := cx*cx + cy*cy; dSq < minDistSq {
			minDistSq = dSq
		}
	}
	return math.Sqrt(minDistSq) * earthRadiusKm, nil
}
