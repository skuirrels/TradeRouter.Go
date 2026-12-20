package traderouter

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func almostEqual(t *testing.T, got, want, tol float64, msg string) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.9f, want %.9f (diff %.9f > tol %.9f)", msg, got, want, math.Abs(got-want), tol)
	}
}

func TestUnitParsingAndFactors(t *testing.T) {
	cases := []struct {
		raw    string
		unit   DistanceUnit
		factor float64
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
		{" Kilometers ", UnitKm, 0.001},
		{"METER", UnitMeters, 1.0},
		{"miles", UnitMiles, 0.000621371192},
		{"foot", UnitFeet, 3.28084},
		{"inches", UnitInches, 39.370},
		{"degree", UnitDegrees, 1.0 / 111325.0},
		{"cm", UnitCentimeters, 100.0},
		{"radians", UnitRadians, 1.0 / 6371008.8},
		{"NauticalMiles", UnitNauticalMiles, 0.000539956803},
		{"nautical", UnitNauticalMiles, 0.000539956803},
		{"yard", UnitYards, 1.0936132983377078},
		{"", UnitKm, 0.001},
		{"   ", UnitKm, 0.001},
	}
	for _, tc := range cases {
		u, err := ParseDistanceUnit(tc.raw)
		if err != nil {
			t.Fatalf("ParseDistanceUnit(%q) error: %v", tc.raw, err)
		}
		if u != tc.unit {
			t.Fatalf("ParseDistanceUnit(%q) = %v, want %v", tc.raw, u, tc.unit)
		}
		f, err := u.ConversionFactorFromMeters()
		if err != nil {
			t.Fatalf("ConversionFactorFromMeters(%v) error: %v", u, err)
		}
		almostEqual(t, f, tc.factor, 1e-6, tc.raw)
	}

	if _, err := ParseDistanceUnit("furlong"); !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), "Unsupported distance unit: 'furlong'") {
		t.Fatalf("expected invalid unit error, got %v", err)
	}
}

func TestUnitRoundTripAndSpeedCoefficient(t *testing.T) {
	for _, u := range AllDistanceUnits() {
		s, err := u.UnitString()
		if err != nil {
			t.Fatalf("UnitString(%v) error: %v", u, err)
		}
		parsed, err := ParseDistanceUnit(s)
		if err != nil || parsed != u {
			t.Fatalf("round trip failed for %v -> %q -> %v (%v)", u, s, parsed, err)
		}
		factor, _ := u.ConversionFactorFromMeters()
		coef, _ := u.SpeedCoefficient()
		expected := 1852.0 * factor
		almostEqual(t, coef, expected, expected*1e-5, s)
	}

	invalid := DistanceUnit(999)
	if _, err := invalid.UnitString(); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange, got %v", err)
	}
	if _, err := invalid.ConversionFactorFromMeters(); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrOutOfRange to match ErrInvalidArgument, got %v", err)
	}
	if _, err := invalid.SpeedCoefficient(); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("expected ErrOutOfRange, got %v", err)
	}
}

func TestHaversineAndDuration(t *testing.T) {
	london := Coordinate{Longitude: -0.1278, Latitude: 51.5074}
	paris := Coordinate{Longitude: 2.3522, Latitude: 48.8566}
	distKm, err := Distance(london, paris, UnitKm)
	if err != nil || distKm < 340 || distKm > 350 {
		t.Fatalf("London-Paris km: got %v, err %v", distKm, err)
	}
	distNaut, _ := Distance(london, paris, UnitNauticalMiles)
	if distNaut < 180 || distNaut > 190 {
		t.Fatalf("London-Paris naut: got %v", distNaut)
	}
	distMiles, _ := Distance(london, paris, UnitMiles)
	if distMiles < 210 || distMiles > 220 {
		t.Fatalf("London-Paris mi: got %v", distMiles)
	}

	dur, err := CalculateDurationHours(24.0, 240.0, UnitNauticalMiles)
	if err != nil {
		t.Fatalf("duration error: %v", err)
	}
	almostEqual(t, dur, 10.0, 1e-4, "240 nm @ 24 kn")

	pt := Coordinate{Longitude: 121.47, Latitude: 31.23}
	zero, err := DistanceKm(pt, pt)
	if err != nil || zero != 0.0 || math.IsNaN(zero) {
		t.Fatalf("identical points: got %v, err %v", zero, err)
	}

	if _, err := DistanceKm(Coordinate{0, 91}, Coordinate{0, 0}); err == nil || !strings.Contains(err.Error(), "Latitude") {
		t.Fatalf("expected latitude error, got %v", err)
	}

	if got := (Coordinate{Longitude: -0.19, Latitude: 51.1}).String(); got != "[-0.190000, 51.100000]" {
		t.Fatalf("Coordinate.String() = %q", got)
	}
}

func TestRouteLengthAndDurationConsistentAcrossUnits(t *testing.T) {
	origin := Coordinate{5.333333, 43.333333}
	dest := Coordinate{18.366667, -33.916667}
	inKm, err := Calculate(origin, dest, NewOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range AllDistanceUnits() {
		opts := NewOptions()
		opts.Units = u
		inUnit, err := Calculate(origin, dest, opts)
		if err != nil {
			t.Fatalf("unit %v error: %v", u, err)
		}
		factor, _ := u.ConversionFactorFromMeters()
		expected := inKm.Properties.Length * 1000.0 * factor
		unitStr, _ := u.UnitString()
		if inUnit.Properties.Units != unitStr {
			t.Fatalf("got unit %q, want %q", inUnit.Properties.Units, unitStr)
		}
		almostEqual(t, inUnit.Properties.Length, expected, expected*1e-9, unitStr)
		almostEqual(t, inUnit.Properties.DurationHours, inKm.Properties.DurationHours, inKm.Properties.DurationHours*1e-5, unitStr)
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
