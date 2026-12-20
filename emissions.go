package traderouter

import "math"

// AirCargoService specifies how an air leg's cargo flies, selecting its GLEC emission intensity.
type AirCargoService int

const (
	// AirServiceUnknown uses GLEC's weighted average of 55% belly freight and 45% freighter.
	AirServiceUnknown AirCargoService = iota
	// AirServiceFreighter uses the all-cargo aircraft factor.
	AirServiceFreighter
	// AirServiceBelly uses the passenger aircraft belly-hold factor.
	AirServiceBelly
)

// IsValid reports whether s is a defined AirCargoService.
func (s AirCargoService) IsValid() bool {
	return s >= AirServiceUnknown && s <= AirServiceBelly
}

// WireString returns the canonical lower-case identifier for GeoJSON output.
func (s AirCargoService) WireString() (string, error) {
	switch s {
	case AirServiceUnknown:
		return "unknown", nil
	case AirServiceFreighter:
		return "freighter", nil
	case AirServiceBelly:
		return "belly", nil
	default:
		return "", rangeErrorf("airService", "unknown air cargo service: %d", s)
	}
}

// EmissionFactors holds well-to-wheel CO2e emission intensities per transport mode (g CO2e per t-km).
type EmissionFactors struct {
	SeaGramsPerTeuKm                   float64
	AverageTonnesPerTeu                float64
	SeaGramsPerTonneKm                 float64
	RoadGramsPerTonneKm                float64
	RailGramsPerTonneKm                float64
	RailNorthAmericaGramsPerTonneKm    float64
	AirShortHaulMaxKm                  float64
	AirFreighterShortHaulGramsPerTonne float64
	AirFreighterLongHaulGramsPerTonne  float64
	AirBellyShortHaulGramsPerTonne     float64
	AirBellyLongHaulGramsPerTonne      float64
	AirUnknownShortHaulGramsPerTonne   float64
	AirUnknownLongHaulGramsPerTonne    float64
}

// GlecDefaults returns a fresh EmissionFactors configured with GLEC Framework v3.3 defaults.
func GlecDefaults() *EmissionFactors {
	return &EmissionFactors{
		SeaGramsPerTeuKm:                   73.4,
		AverageTonnesPerTeu:                10.0,
		SeaGramsPerTonneKm:                 7.34,
		RoadGramsPerTonneKm:                125.0,
		RailGramsPerTonneKm:                30.7,
		RailNorthAmericaGramsPerTonneKm:    16.1,
		AirShortHaulMaxKm:                  1500.0,
		AirFreighterShortHaulGramsPerTonne: 1512.0,
		AirFreighterLongHaulGramsPerTonne:  638.0,
		AirBellyShortHaulGramsPerTonne:     1332.0,
		AirBellyLongHaulGramsPerTonne:      930.0,
		AirUnknownShortHaulGramsPerTonne:   1413.0,
		AirUnknownLongHaulGramsPerTonne:    799.0,
	}
}

// GlecV32Defaults returns a fresh EmissionFactors configured with GLEC Framework v3.2 defaults.
func GlecV32Defaults() *EmissionFactors {
	f := GlecDefaults()
	f.SeaGramsPerTeuKm = 71.7
	f.SeaGramsPerTonneKm = 7.17
	f.AirFreighterShortHaulGramsPerTonne = 1516.0
	f.AirFreighterLongHaulGramsPerTonne = 608.0
	f.AirBellyShortHaulGramsPerTonne = 1239.0
	f.AirBellyLongHaulGramsPerTonne = 936.0
	f.AirUnknownShortHaulGramsPerTonne = 1363.0
	f.AirUnknownLongHaulGramsPerTonne = 788.0
	return f
}

// GramsPerTonneKm returns the emission intensity for mode, distanceKm, and airService.
func (f *EmissionFactors) GramsPerTonneKm(mode TransportMode, distanceKm float64, airService AirCargoService) (float64, error) {
	switch mode {
	case ModeSea:
		return f.SeaGramsPerTonneKm, nil
	case ModeRoad:
		return f.RoadGramsPerTonneKm, nil
	case ModeRail:
		return f.RailGramsPerTonneKm, nil
	case ModeAir:
		shortHaul := distanceKm < f.AirShortHaulMaxKm
		switch airService {
		case AirServiceFreighter:
			if shortHaul {
				return f.AirFreighterShortHaulGramsPerTonne, nil
			}
			return f.AirFreighterLongHaulGramsPerTonne, nil
		case AirServiceBelly:
			if shortHaul {
				return f.AirBellyShortHaulGramsPerTonne, nil
			}
			return f.AirBellyLongHaulGramsPerTonne, nil
		case AirServiceUnknown:
			if shortHaul {
				return f.AirUnknownShortHaulGramsPerTonne, nil
			}
			return f.AirUnknownLongHaulGramsPerTonne, nil
		default:
			return 0, rangeErrorf("airService", "unknown air cargo service: %d", airService)
		}
	default:
		return 0, rangeErrorf("mode", "unknown transport mode: %d", mode)
	}
}

// Validate checks that every emission factor is finite and non-negative (and AverageTonnesPerTeu > 0).
func (f *EmissionFactors) Validate() error {
	if err := validateNonNegativeFactor(f.SeaGramsPerTeuKm, "SeaGramsPerTeuKm"); err != nil {
		return err
	}
	if math.IsNaN(f.AverageTonnesPerTeu) || math.IsInf(f.AverageTonnesPerTeu, 0) || f.AverageTonnesPerTeu <= 0 {
		return rangeErrorf("AverageTonnesPerTeu", "Average tonnes per TEU must be finite and positive.")
	}
	checks := []struct {
		val  float64
		name string
	}{
		{f.SeaGramsPerTonneKm, "SeaGramsPerTonneKm"},
		{f.RoadGramsPerTonneKm, "RoadGramsPerTonneKm"},
		{f.RailGramsPerTonneKm, "RailGramsPerTonneKm"},
		{f.RailNorthAmericaGramsPerTonneKm, "RailNorthAmericaGramsPerTonneKm"},
		{f.AirShortHaulMaxKm, "AirShortHaulMaxKm"},
		{f.AirFreighterShortHaulGramsPerTonne, "AirFreighterShortHaulGramsPerTonne"},
		{f.AirFreighterLongHaulGramsPerTonne, "AirFreighterLongHaulGramsPerTonne"},
		{f.AirBellyShortHaulGramsPerTonne, "AirBellyShortHaulGramsPerTonne"},
		{f.AirBellyLongHaulGramsPerTonne, "AirBellyLongHaulGramsPerTonne"},
		{f.AirUnknownShortHaulGramsPerTonne, "AirUnknownShortHaulGramsPerTonne"},
		{f.AirUnknownLongHaulGramsPerTonne, "AirUnknownLongHaulGramsPerTonne"},
	}
	for _, c := range checks {
		if err := validateNonNegativeFactor(c.val, c.name); err != nil {
			return err
		}
	}
	return nil
}

func validateNonNegativeFactor(val float64, name string) error {
	if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return rangeErrorf(name, "Emission factors must be finite and non-negative.")
	}
	return nil
}
