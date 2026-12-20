package traderouter

// Sea service operational allowance constants.
const (
	DefaultSeaAllowanceFraction = 0.20
	SeaAllowanceOverrideLabel   = "override"
	SeaAllowanceDefaultLabel    = "default"
)

var seaAllowanceFractions = map[string]float64{
	"asia-north-europe":       0.63,
	"asia-mediterranean":      1.33,
	"gulf-europe":             1.57,
	"transpacific":            0.12,
	"panama":                  0.24,
	"transatlantic":           0.80,
	"asia-north-europe-cape":  0.22,
	"asia-mediterranean-cape": 0.37,
	"gulf-europe-cape":        0.46,
	SeaAllowanceDefaultLabel:  DefaultSeaAllowanceFraction,
}

// SeaAllowanceFractions returns a copy of the fitted corridor allowance table.
func SeaAllowanceFractions() map[string]float64 {
	out := make(map[string]float64, len(seaAllowanceFractions))
	for k, v := range seaAllowanceFractions {
		out[k] = v
	}
	return out
}

// ResolveSeaServiceAllowance picks the trade corridor and operational allowance fraction
// for a sea leg from its traversed passages and endpoints.
func ResolveSeaServiceAllowance(traversedPassages []string, from, to Coordinate) (string, float64) {
	var seen uint16
	for _, p := range traversedPassages {
		seen |= passageBit(p)
	}
	has := func(p string) bool {
		return seen&passageBit(p) != 0
	}

	suez := has(PassageSuez)
	panama := has(PassagePanama)
	ormuz := has(PassageOrmuz)
	gibraltar := has(PassageGibraltar)
	southAfrica := has(PassageSouthAfrica)
	eastOfIndia := has(PassageMalacca) || has(PassageSunda)

	lonFrom := from.WithNormalizedLongitude().Longitude
	lonTo := to.WithNormalizedLongitude().Longitude
	americanEnd := inAmericas(lonFrom) || inAmericas(lonTo)
	europeanEnd := inEurope(lonFrom, from.Latitude) || inEurope(lonTo, to.Latitude)
	eastAsianEnd := lonFrom >= 90.0 || lonTo >= 90.0

	var corridor string
	switch {
	case panama && americanEnd:
		corridor = "panama"
	case suez && ormuz:
		corridor = "gulf-europe"
	case suez && eastOfIndia:
		if gibraltar {
			if americanEnd {
				corridor = SeaAllowanceDefaultLabel
			} else {
				corridor = "asia-north-europe"
			}
		} else {
			corridor = "asia-mediterranean"
		}
	case !suez && europeanEnd && southAfrica && ormuz:
		corridor = "gulf-europe-cape"
	case !suez && europeanEnd && !americanEnd && ((eastOfIndia && southAfrica) || (panama && eastAsianEnd)):
		if gibraltar {
			corridor = "asia-mediterranean-cape"
		} else {
			corridor = "asia-north-europe-cape"
		}
	case !suez && crossesPacific(lonFrom, lonTo):
		corridor = "transpacific"
	case !suez && crossesAtlantic(lonFrom, lonTo):
		corridor = "transatlantic"
	default:
		corridor = SeaAllowanceDefaultLabel
	}
	return corridor, seaAllowanceFractions[corridor]
}

func crossesPacific(lonA, lonB float64) bool {
	return (lonA >= 90.0 && lonB <= -90.0) || (lonB >= 90.0 && lonA <= -90.0)
}

func crossesAtlantic(lonA, lonB float64) bool {
	return (inEuropeOrAfrica(lonA) && inAmericas(lonB)) || (inEuropeOrAfrica(lonB) && inAmericas(lonA))
}

func inEuropeOrAfrica(lon float64) bool {
	return lon >= -30.0 && lon <= 60.0
}

func inEurope(lon, lat float64) bool {
	return lat >= 30.0 && lon >= -30.0 && lon <= 42.0
}

func inAmericas(lon float64) bool {
	return lon < -30.0 && lon > -170.0
}
