package traderouter

import (
	"fmt"
	"math"
	"strings"
)

const (
	// avgEarthRadiusMeters is the WGS84 mean Earth radius used by Haversine and radian conversions.
	avgEarthRadiusMeters = 6371008.8
	earthRadiusKm        = avgEarthRadiusMeters / 1000.0
	degToRad             = math.Pi / 180.0
	radToDeg             = 180.0 / math.Pi
)

// Coordinate represents a geographic coordinate with Longitude (X) and Latitude (Y) in degrees.
type Coordinate struct {
	Longitude float64
	Latitude  float64
}

// Validate checks that Latitude is finite and within [-90, 90] and Longitude is finite.
func (c Coordinate) Validate() error {
	if math.IsNaN(c.Latitude) || math.IsInf(c.Latitude, 0) ||
		math.IsNaN(c.Longitude) || math.IsInf(c.Longitude, 0) {
		return argErrorf("invalid coordinate values: (%v, %v)", c.Longitude, c.Latitude)
	}
	if c.Latitude < -90.0 || c.Latitude > 90.0 {
		return argErrorf("Latitude must be between -90 and 90 degrees. Received: %v", c.Latitude)
	}
	return nil
}

// WithNormalizedLongitude returns a copy of c with Longitude wrapped into [-180, 180).
func (c Coordinate) WithNormalizedLongitude() Coordinate {
	if c.Longitude >= -180.0 && c.Longitude < 180.0 {
		return Coordinate{Longitude: c.Longitude + 0.0, Latitude: c.Latitude}
	}
	lon := math.Mod(math.Mod(c.Longitude, 360.0)+540.0, 360.0) - 180.0
	return Coordinate{Longitude: lon + 0.0, Latitude: c.Latitude}
}

// CoordinateFromSlice constructs a Coordinate from a [longitude, latitude] slice.
func CoordinateFromSlice(coords []float64) (Coordinate, error) {
	if len(coords) < 2 {
		return Coordinate{}, argErrorf("coordinate slice must contain at least 2 elements [lon, lat]")
	}
	return Coordinate{Longitude: coords[0], Latitude: coords[1]}, nil
}

// String formats the coordinate as "[lon, lat]" with 6 fixed decimals in invariant format.
func (c Coordinate) String() string {
	return fmt.Sprintf("[%.6f, %.6f]", c.Longitude, c.Latitude)
}

// DistanceUnit enumerates supported distance units for route length calculations.
type DistanceUnit int

const (
	// UnitKm represents kilometers (default).
	UnitKm DistanceUnit = iota
	// UnitMeters represents meters.
	UnitMeters
	// UnitMiles represents statute miles.
	UnitMiles
	// UnitFeet represents feet.
	UnitFeet
	// UnitInches represents inches.
	UnitInches
	// UnitDegrees represents arc degrees.
	UnitDegrees
	// UnitCentimeters represents centimeters.
	UnitCentimeters
	// UnitRadians represents radians.
	UnitRadians
	// UnitNauticalMiles represents nautical miles.
	UnitNauticalMiles
	// UnitYards represents yards.
	UnitYards
)

// AllDistanceUnits returns every recognized DistanceUnit value.
func AllDistanceUnits() []DistanceUnit {
	return []DistanceUnit{
		UnitKm, UnitMeters, UnitMiles, UnitFeet, UnitInches,
		UnitDegrees, UnitCentimeters, UnitRadians, UnitNauticalMiles, UnitYards,
	}
}

// IsValid reports whether u is a defined DistanceUnit.
func (u DistanceUnit) IsValid() bool {
	return u >= UnitKm && u <= UnitYards
}

// ParseDistanceUnit converts a unit name or alias (e.g. "km", "mi", "naut") to a DistanceUnit.
// A blank string defaults to UnitKm.
func ParseDistanceUnit(unitStr string) (DistanceUnit, error) {
	trimmed := strings.TrimSpace(unitStr)
	if trimmed == "" {
		return UnitKm, nil
	}
	switch strings.ToLower(trimmed) {
	case "km", "kilometer", "kilometers":
		return UnitKm, nil
	case "m", "meter", "meters":
		return UnitMeters, nil
	case "mi", "mile", "miles":
		return UnitMiles, nil
	case "ft", "foot", "feet":
		return UnitFeet, nil
	case "in", "inch", "inches":
		return UnitInches, nil
	case "deg", "degree", "degrees":
		return UnitDegrees, nil
	case "cen", "cm", "centimeter", "centimeters":
		return UnitCentimeters, nil
	case "rad", "radian", "radians":
		return UnitRadians, nil
	case "naut", "nm", "nautical", "nauticalmile", "nauticalmiles":
		return UnitNauticalMiles, nil
	case "yd", "yard", "yards":
		return UnitYards, nil
	default:
		return UnitKm, argErrorf("Unsupported distance unit: '%s'. Valid units: km, m, mi, ft, in, deg, cen, rad, naut, yd.", unitStr)
	}
}

// UnitString returns the canonical string identifier for u.
func (u DistanceUnit) UnitString() (string, error) {
	switch u {
	case UnitKm:
		return "km", nil
	case UnitMeters:
		return "m", nil
	case UnitMiles:
		return "mi", nil
	case UnitFeet:
		return "ft", nil
	case UnitInches:
		return "in", nil
	case UnitDegrees:
		return "deg", nil
	case UnitCentimeters:
		return "cen", nil
	case UnitRadians:
		return "rad", nil
	case UnitNauticalMiles:
		return "naut", nil
	case UnitYards:
		return "yd", nil
	default:
		return "", rangeErrorf("units", "unknown distance unit: %d", u)
	}
}

// ConversionFactorFromMeters returns the multiplier converting meters into u.
func (u DistanceUnit) ConversionFactorFromMeters() (float64, error) {
	switch u {
	case UnitKm:
		return 0.001, nil
	case UnitMeters:
		return 1.0, nil
	case UnitMiles:
		return 0.000621371192, nil
	case UnitFeet:
		return 3.28084, nil
	case UnitInches:
		return 39.370, nil
	case UnitDegrees:
		return 1.0 / 111325.0, nil
	case UnitCentimeters:
		return 100.0, nil
	case UnitRadians:
		return 1.0 / avgEarthRadiusMeters, nil
	case UnitNauticalMiles:
		return 0.000539956803, nil
	case UnitYards:
		return 1.0936132983377078, nil
	default:
		return 0, rangeErrorf("units", "unknown distance unit: %d", u)
	}
}

// SpeedCoefficient returns the factor converting speed in knots to u per hour.
func (u DistanceUnit) SpeedCoefficient() (float64, error) {
	switch u {
	case UnitKm:
		return 1.852, nil
	case UnitMeters:
		return 1852.0, nil
	case UnitMiles:
		return 1.15078, nil
	case UnitFeet:
		return 6076.12, nil
	case UnitInches:
		return 72913.4, nil
	case UnitDegrees:
		return 1852.0 / 111325.0, nil
	case UnitCentimeters:
		return 185200.0, nil
	case UnitRadians:
		return 1852.0 / avgEarthRadiusMeters, nil
	case UnitNauticalMiles:
		return 1.0, nil
	case UnitYards:
		return 2025.37, nil
	default:
		return 0, rangeErrorf("units", "unknown distance unit: %d", u)
	}
}

// Distance calculates the Haversine great-circle distance between c1 and c2 in unit.
func Distance(c1, c2 Coordinate, unit DistanceUnit) (float64, error) {
	if err := c1.Validate(); err != nil {
		return 0, err
	}
	if err := c2.Validate(); err != nil {
		return 0, err
	}
	factor, err := unit.ConversionFactorFromMeters()
	if err != nil {
		return 0, err
	}
	return distanceMetersUnchecked(c1, c2) * factor, nil
}

// DistanceKm calculates the Haversine great-circle distance between c1 and c2 in kilometers.
func DistanceKm(c1, c2 Coordinate) (float64, error) {
	if err := c1.Validate(); err != nil {
		return 0, err
	}
	if err := c2.Validate(); err != nil {
		return 0, err
	}
	return distanceKmUnchecked(c1, c2), nil
}

func distanceMetersUnchecked(c1, c2 Coordinate) float64 {
	if c1 == c2 {
		return 0.0
	}
	dLat := (c2.Latitude - c1.Latitude) * degToRad
	dLon := (c2.Longitude - c1.Longitude) * degToRad
	lat1 := c1.Latitude * degToRad
	lat2 := c2.Latitude * degToRad

	sinHalfDLat := math.Sin(dLat * 0.5)
	sinHalfDLon := math.Sin(dLon * 0.5)

	a := sinHalfDLat*sinHalfDLat + sinHalfDLon*sinHalfDLon*math.Cos(lat1)*math.Cos(lat2)
	if a < 0.0 {
		a = 0.0
	} else if a > 1.0 {
		a = 1.0
	}
	b := 2.0 * math.Atan2(math.Sqrt(a), math.Sqrt(1.0-a))
	return b * avgEarthRadiusMeters
}

func distanceKmUnchecked(c1, c2 Coordinate) float64 {
	if c1 == c2 {
		return 0.0
	}
	dLat := (c2.Latitude - c1.Latitude) * degToRad
	dLon := (c2.Longitude - c1.Longitude) * degToRad
	lat1 := c1.Latitude * degToRad
	lat2 := c2.Latitude * degToRad

	sinHalfDLat := math.Sin(dLat * 0.5)
	sinHalfDLon := math.Sin(dLon * 0.5)

	a := sinHalfDLat*sinHalfDLat + math.Cos(lat1)*math.Cos(lat2)*sinHalfDLon*sinHalfDLon
	if a < 0.0 {
		a = 0.0
	} else if a > 1.0 {
		a = 1.0
	}
	return earthRadiusKm * 2.0 * math.Atan2(math.Sqrt(a), math.Sqrt(1.0-a))
}

// CalculatePathLength returns the total great-circle length along coords in unit.
func CalculatePathLength(coords []Coordinate, unit DistanceUnit) (float64, error) {
	factor, err := unit.ConversionFactorFromMeters()
	if err != nil {
		return 0, err
	}
	for _, c := range coords {
		if err := c.Validate(); err != nil {
			return 0, err
		}
	}
	if len(coords) < 2 {
		return 0, nil
	}
	var total float64
	for i := 0; i < len(coords)-1; i++ {
		total += distanceMetersUnchecked(coords[i], coords[i+1]) * factor
	}
	return total, nil
}

// CalculateDurationHours computes travelling duration in hours given speedKnots and length in unit.
func CalculateDurationHours(speedKnots, length float64, unit DistanceUnit) (float64, error) {
	if math.IsNaN(speedKnots) || math.IsInf(speedKnots, 0) || speedKnots <= 0 {
		return 0, rangeErrorf("speedKnots", "speed must be a finite positive value: %v", speedKnots)
	}
	if math.IsNaN(length) || math.IsInf(length, 0) || length < 0 {
		return 0, rangeErrorf("length", "length must be a finite non-negative value: %v", length)
	}
	speedCoef, err := unit.SpeedCoefficient()
	if err != nil {
		return 0, err
	}
	if length == 0 {
		return 0, nil
	}
	return length / (speedKnots * speedCoef), nil
}

// UnitSphereDistanceSquared computes the squared chord distance between c1 and c2 on a unit sphere.
// Its ordering matches great-circle distance.
func UnitSphereDistanceSquared(c1, c2 Coordinate) (float64, error) {
	x1, y1, z1, err := toUnitVector(c1)
	if err != nil {
		return 0, err
	}
	x2, y2, z2, err := toUnitVector(c2)
	if err != nil {
		return 0, err
	}
	dx := x1 - x2
	dy := y1 - y2
	dz := z1 - z2
	return dx*dx + dy*dy + dz*dz, nil
}

func unitSphereDistanceSquaredUnchecked(c1, c2 Coordinate) float64 {
	x1, y1, z1 := toUnitVectorUnchecked(c1)
	x2, y2, z2 := toUnitVectorUnchecked(c2)
	dx := x1 - x2
	dy := y1 - y2
	dz := z1 - z2
	return dx*dx + dy*dy + dz*dz
}

func toUnitVector(c Coordinate) (float64, float64, float64, error) {
	if err := c.Validate(); err != nil {
		return 0, 0, 0, err
	}
	x, y, z := toUnitVectorUnchecked(c)
	return x, y, z, nil
}

func toUnitVectorUnchecked(c Coordinate) (float64, float64, float64) {
	lat := c.Latitude * degToRad
	lon := c.Longitude * degToRad
	sinLat, cosLat := math.Sincos(lat)
	sinLon, cosLon := math.Sincos(lon)
	return cosLat * cosLon, cosLat * sinLon, sinLat
}
