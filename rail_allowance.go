package traderouter

import "strings"

// MinimumClassIDistanceKm is the track distance (1,000 km) a Class I railroad must own
// along a routed rail leg to count as carrying that leg.
const MinimumClassIDistanceKm = 1000.0

// RailSegment holds the track owner mark and length in km of one segment of a routed rail path.
type RailSegment struct {
	Owner string
	Km    float64
}

var classIRailroads = map[string]struct{}{
	"BNSF": {},
	"CN":   {},
	"CPKC": {},
	"CSXT": {},
	"NS":   {},
	"UP":   {},
}

var borderCountries = map[string]struct{}{
	"CA": {},
	"MX": {},
	"US": {},
}

// ClassIRailroads returns a copy of the six AAR Class I railroad reporting marks.
func ClassIRailroads() map[string]struct{} {
	out := make(map[string]struct{}, len(classIRailroads))
	for k := range classIRailroads {
		out[k] = struct{}{}
	}
	return out
}

// BorderCountries returns a copy of the North American ISO 3166-1 country codes for border counts.
func BorderCountries() map[string]struct{} {
	out := make(map[string]struct{}, len(borderCountries))
	for k := range borderCountries {
		out[k] = struct{}{}
	}
	return out
}

// CountClassIInterchanges estimates interchanges on a routed rail leg as the number of
// Class I railroads owning at least MinimumClassIDistanceKm of its track, minus one.
func CountClassIInterchanges(segments []RailSegment) int {
	if len(segments) == 0 {
		return 0
	}
	var kmByRailroad map[string]float64
	for _, seg := range segments {
		if seg.Owner == "" {
			continue
		}
		if _, ok := classIRailroads[seg.Owner]; ok {
			if kmByRailroad == nil {
				kmByRailroad = make(map[string]float64, 6)
			}
			kmByRailroad[seg.Owner] += seg.Km
		}
	}
	count := 0
	for _, km := range kmByRailroad {
		if km >= MinimumClassIDistanceKm {
			count++
		}
	}
	if count <= 1 {
		return 0
	}
	return count - 1
}

// CountBorderCrossings counts US-CA / US-MX border crossings (1), CA-MX (2), or 0 otherwise.
func CountBorderCrossings(fromCountry, toCountry string) int {
	if fromCountry == "" || toCountry == "" {
		return 0
	}
	if _, ok := borderCountries[fromCountry]; !ok {
		return 0
	}
	if _, ok := borderCountries[toCountry]; !ok {
		return 0
	}
	if fromCountry == toCountry {
		return 0
	}
	if fromCountry == "US" || toCountry == "US" {
		return 1
	}
	return 2
}

func countryOfLocation(loc ResolvedLocation) string {
	code := loc.Code
	if len(code) != 5 || !isASCIILetter(code[0]) || !isASCIILetter(code[1]) {
		return ""
	}
	return strings.ToUpper(code[:2])
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
