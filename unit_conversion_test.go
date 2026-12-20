package traderouter

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestUnitParsingAndFactors_ShouldMatchExpected(t *testing.T) {
	cases := []struct {
		unitStr        string
		expectedUnit   DistanceUnit
		expectedFactor float64
	}{
		{"km", UnitKm, 0.001},
		{"m", UnitMeters, 1.0},
		{"mi", UnitMiles, 0.000621371192},
		{"ft", UnitFeet, 3.28084},
		{"in", UnitInches, 39.370},
		{"deg", UnitDegrees, 1.0 / 111325.0},
		{"cen", UnitCentimeters, 100.0},
		{"rad", UnitRadians, 1.0 / 6371008.8},
		{"naut", UnitNauticalMiles, 0.000539956803},
		{"nm", UnitNauticalMiles, 0.000539956803},
		{"yd", UnitYards, 1.0936132983377078},
	}

	for _, tc := range cases {
		t.Run(tc.unitStr, func(t *testing.T) {
			parsed, err := ParseDistanceUnit(tc.unitStr)
			if err != nil {
				t.Fatalf("ParseDistanceUnit(%q) error: %v", tc.unitStr, err)
			}
			if parsed != tc.expectedUnit {
				t.Fatalf("ParseDistanceUnit(%q) = %v, want %v", tc.unitStr, parsed, tc.expectedUnit)
			}

			factor, err := parsed.ConversionFactorFromMeters()
			if err != nil {
				t.Fatalf("ConversionFactorFromMeters(%v) error: %v", parsed, err)
			}
			almostEqual(t, factor, tc.expectedFactor, 1e-6, tc.unitStr)
		})
	}
}

func TestSpeedCoefficient_ShouldConvertKnotsCorrectly(t *testing.T) {
	cases := []struct {
		name         string
		unit         DistanceUnit
		expectedCoef float64
	}{
		{"km", UnitKm, 1.852},
		{"m", UnitMeters, 1852.0},
		{"mi", UnitMiles, 1.15078},
		{"naut", UnitNauticalMiles, 1.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			coef, err := tc.unit.SpeedCoefficient()
			if err != nil {
				t.Fatalf("SpeedCoefficient(%v) error: %v", tc.unit, err)
			}
			almostEqual(t, coef, tc.expectedCoef, 1e-4, tc.name)
		})
	}
}

func TestHaversineDistance_KnownPoints_ShouldBeAccurate(t *testing.T) {
	// London (0.1278 W, 51.5074 N) to Paris (2.3522 E, 48.8566 N) ~ 343 km
	london := Coordinate{Longitude: -0.1278, Latitude: 51.5074}
	paris := Coordinate{Longitude: 2.3522, Latitude: 48.8566}

	distKm, err := Distance(london, paris, UnitKm)
	if err != nil {
		t.Fatalf("Distance(km) error: %v", err)
	}
	if distKm < 340.0 || distKm > 350.0 {
		t.Fatalf("London-Paris km = %v, want in [340.0, 350.0]", distKm)
	}

	distNaut, err := Distance(london, paris, UnitNauticalMiles)
	if err != nil {
		t.Fatalf("Distance(naut) error: %v", err)
	}
	if distNaut < 180.0 || distNaut > 190.0 {
		t.Fatalf("London-Paris naut = %v, want in [180.0, 190.0]", distNaut)
	}

	distMiles, err := Distance(london, paris, UnitMiles)
	if err != nil {
		t.Fatalf("Distance(mi) error: %v", err)
	}
	if distMiles < 210.0 || distMiles > 220.0 {
		t.Fatalf("London-Paris mi = %v, want in [210.0, 220.0]", distMiles)
	}
}

func TestDurationHours_Calculation_ShouldBeAccurate(t *testing.T) {
	// 240 nautical miles at 24 knots should take exactly 10 hours
	duration, err := CalculateDurationHours(24.0, 240.0, UnitNauticalMiles)
	if err != nil {
		t.Fatalf("CalculateDurationHours(naut) error: %v", err)
	}
	almostEqual(t, duration, 10.0, 1e-4, "240 nm at 24 kn")

	// 1852 km at 24 knots (~44.448 km/h) should take ~41.67 hours
	kmDuration, err := CalculateDurationHours(24.0, 1852.0, UnitKm)
	if err != nil {
		t.Fatalf("CalculateDurationHours(km) error: %v", err)
	}
	almostEqual(t, kmDuration, 1852.0/(24.0*1.852), 1e-4, "1852 km at 24 kn")
}

func TestHaversineDistance_IdenticalCoordinates_ReturnsZeroWithoutNaN(t *testing.T) {
	pt := Coordinate{Longitude: 121.47, Latitude: 31.23}

	dist, err := Distance(pt, pt, UnitKm)
	if err != nil {
		t.Fatalf("Distance error: %v", err)
	}
	if dist != 0.0 || math.IsNaN(dist) {
		t.Fatalf("Distance(pt, pt) = %v, want 0.0 without NaN", dist)
	}

	distKm, err := DistanceKm(pt, pt)
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	if distKm != 0.0 || math.IsNaN(distKm) {
		t.Fatalf("DistanceKm(pt, pt) = %v, want 0.0 without NaN", distKm)
	}
}

func TestUnknownDistanceUnit_IsRejectedByPublicConversionHelpers(t *testing.T) {
	invalid := DistanceUnit(999)

	_, err := invalid.UnitString()
	assertErrIs(t, err, ErrOutOfRange, "")

	_, err = invalid.ConversionFactorFromMeters()
	assertErrIs(t, err, ErrOutOfRange, "")

	_, err = invalid.SpeedCoefficient()
	assertErrIs(t, err, ErrOutOfRange, "")
}

func TestHaversineDistance_RejectsInvalidCoordinates(t *testing.T) {
	_, err := DistanceKm(Coordinate{Longitude: 0, Latitude: 91}, Coordinate{Longitude: 0, Latitude: 0})
	assertErrIs(t, err, ErrInvalidArgument, "Latitude")
}

func TestUnitString_RoundTripsThroughParse(t *testing.T) {
	for _, unit := range AllDistanceUnits() {
		unitStr, err := unit.UnitString()
		if err != nil {
			t.Fatalf("UnitString(%v) error: %v", unit, err)
		}
		t.Run(unitStr, func(t *testing.T) {
			parsed, err := ParseDistanceUnit(unitStr)
			if err != nil {
				t.Fatalf("ParseDistanceUnit(%q) error: %v", unitStr, err)
			}
			if parsed != unit {
				t.Fatalf("ParseDistanceUnit(%q) = %v, want %v", unitStr, parsed, unit)
			}
		})
	}
}

func TestSpeedCoefficient_MatchesOneNauticalMileInTheSameUnit(t *testing.T) {
	for _, unit := range AllDistanceUnits() {
		unitStr, err := unit.UnitString()
		if err != nil {
			t.Fatalf("UnitString(%v) error: %v", unit, err)
		}
		t.Run(unitStr, func(t *testing.T) {
			factor, err := unit.ConversionFactorFromMeters()
			if err != nil {
				t.Fatalf("ConversionFactorFromMeters(%v) error: %v", unit, err)
			}
			coef, err := unit.SpeedCoefficient()
			if err != nil {
				t.Fatalf("SpeedCoefficient(%v) error: %v", unit, err)
			}
			oneNauticalMile := 1852.0 * factor
			almostEqual(t, coef, oneNauticalMile, oneNauticalMile*1e-5, unitStr)
		})
	}
}

func TestParse_AcceptsAliasesAndDefaultsBlankToKilometres(t *testing.T) {
	// C# also tests null -> Km; Go strings are non-nullable so "" covers empty/default.
	cases := []struct {
		name     string
		unitStr  string
		expected DistanceUnit
	}{
		{"kilometers_trimmed", " Kilometers ", UnitKm},
		{"meter_upper", "METER", UnitMeters},
		{"miles", "miles", UnitMiles},
		{"foot", "foot", UnitFeet},
		{"inches", "inches", UnitInches},
		{"degree", "degree", UnitDegrees},
		{"cm", "cm", UnitCentimeters},
		{"radians", "radians", UnitRadians},
		{"NauticalMiles", "NauticalMiles", UnitNauticalMiles},
		{"nautical", "nautical", UnitNauticalMiles},
		{"yard", "yard", UnitYards},
		{"empty", "", UnitKm},
		{"whitespace", "   ", UnitKm},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDistanceUnit(tc.unitStr)
			if err != nil {
				t.Fatalf("ParseDistanceUnit(%q) error: %v", tc.unitStr, err)
			}
			if got != tc.expected {
				t.Fatalf("ParseDistanceUnit(%q) = %v, want %v", tc.unitStr, got, tc.expected)
			}
		})
	}
}

func TestParse_RejectsUnknownUnitAndListsValidOnes(t *testing.T) {
	_, err := ParseDistanceUnit("furlong")
	assertErrIs(t, err, ErrInvalidArgument, "")
	const wantPrefix = "Unsupported distance unit: 'furlong'. Valid units:"
	if !strings.HasPrefix(err.Error(), wantPrefix) {
		t.Fatalf("expected error starting with %q, got %q", wantPrefix, err.Error())
	}
}

func TestOptionsUnitString_ReadsAndWritesUnits(t *testing.T) {
	options := NewOptions()
	if err := options.SetUnitString("yd"); err != nil {
		t.Fatalf("SetUnitString(\"yd\") error: %v", err)
	}
	if options.Units != UnitYards {
		t.Fatalf("options.Units = %v, want UnitYards", options.Units)
	}
	unitStr, err := options.UnitString()
	if err != nil {
		t.Fatalf("options.UnitString() error: %v", err)
	}
	if unitStr != "yd" {
		t.Fatalf("options.UnitString() = %q, want \"yd\"", unitStr)
	}

	err = options.SetUnitString("furlong")
	assertErrIs(t, err, ErrInvalidArgument, "")
}

func TestRouteLengthAndDuration_AreConsistentAcrossUnits(t *testing.T) {
	origin := Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	destination := Coordinate{Longitude: 18.366667, Latitude: -33.916667}
	inKm, err := Calculate(origin, destination, NewOptions())
	if err != nil {
		t.Fatalf("Calculate(km) error: %v", err)
	}

	for _, unit := range AllDistanceUnits() {
		unitStr, err := unit.UnitString()
		if err != nil {
			t.Fatalf("UnitString(%v) error: %v", unit, err)
		}
		t.Run(fmt.Sprintf("unit_%s", unitStr), func(t *testing.T) {
			opts := NewOptions()
			opts.Units = unit
			inUnit, err := Calculate(origin, destination, opts)
			if err != nil {
				t.Fatalf("Calculate(%s) error: %v", unitStr, err)
			}

			factor, err := unit.ConversionFactorFromMeters()
			if err != nil {
				t.Fatalf("ConversionFactorFromMeters(%s) error: %v", unitStr, err)
			}
			expectedLength := inKm.Properties.Length * 1000.0 * factor
			if inUnit.Properties.Units != unitStr {
				t.Fatalf("inUnit.Properties.Units = %q, want %q", inUnit.Properties.Units, unitStr)
			}
			almostEqual(t, inUnit.Properties.Length, expectedLength, expectedLength*1e-9, unitStr+" length")
			almostEqual(t, inUnit.Properties.DurationHours, inKm.Properties.DurationHours, inKm.Properties.DurationHours*1e-5, unitStr+" duration")
		})
	}
}

func TestNormalizeLineStringMultiWrap(t *testing.T) {
	// Multiple 360-degree wraps must bring consecutive points within 180 degrees.
	prev := Coordinate{Longitude: 170.0, Latitude: 0.0}
	next := Coordinate{Longitude: -910.0, Latitude: 0.0}
	got := NormalizeLineString(&prev, next)
	if math.Abs(got.Longitude-prev.Longitude) > 180.0 {
		t.Fatalf("NormalizeLineString failed multi-wrap: prev=%v got=%v", prev.Longitude, got.Longitude)
	}
	almostEqual(t, got.Longitude, 170.0, 1e-12, "multi-wrap")

	// Exact 180.0 boundary difference stays untouched (matching .NET).
	prev2 := Coordinate{Longitude: 0.0, Latitude: 0.0}
	next2 := Coordinate{Longitude: -180.0, Latitude: 0.0}
	got2 := NormalizeLineString(&prev2, next2)
	almostEqual(t, got2.Longitude, -180.0, 1e-12, "exact 180 boundary")
}
