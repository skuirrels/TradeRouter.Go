package traderouter

import "strings"

// Known maritime passages, straits, and canals that can be restricted during routing.
const (
	PassageBabalmandab = "babalmandab"
	PassageBosporus    = "bosporus"
	PassageGibraltar   = "gibraltar"
	PassageSuez        = "suez"
	PassagePanama      = "panama"
	PassageOrmuz       = "ormuz"
	PassageNorthwest   = "northwest"
	PassageMalacca     = "malacca"
	PassageSunda       = "sunda"
	PassageChili       = "chili"
	PassageSouthAfrica = "south_africa"
	PassageBering      = "bering"
	PassageDardanelles = "dardanelles"
	PassageVolgaDon    = "volga_don"
	PassageKiel        = "kiel"
)

var allPassagesOrdered = []string{
	PassageBabalmandab,
	PassageBosporus,
	PassageGibraltar,
	PassageSuez,
	PassagePanama,
	PassageOrmuz,
	PassageNorthwest,
	PassageMalacca,
	PassageSunda,
	PassageChili,
	PassageSouthAfrica,
	PassageBering,
	PassageDardanelles,
	PassageVolgaDon,
	PassageKiel,
}

var passageBits = map[string]uint16{
	PassageBabalmandab: 1 << 0,
	PassageBosporus:    1 << 1,
	PassageGibraltar:   1 << 2,
	PassageSuez:        1 << 3,
	PassagePanama:      1 << 4,
	PassageOrmuz:       1 << 5,
	PassageNorthwest:   1 << 6,
	PassageMalacca:     1 << 7,
	PassageSunda:       1 << 8,
	PassageChili:       1 << 9,
	PassageSouthAfrica: 1 << 10,
	PassageBering:      1 << 11,
	PassageDardanelles: 1 << 12,
	PassageVolgaDon:    1 << 13,
	PassageKiel:        1 << 14,
}

var passageDisplayNames = map[string]string{
	PassageBabalmandab: "Bab-el-Mandeb",
	PassageBosporus:    "Bosporus",
	PassageGibraltar:   "Gibraltar",
	PassageSuez:        "Suez",
	PassagePanama:      "Panama",
	PassageOrmuz:       "Hormuz",
	PassageNorthwest:   "Northwest Passage",
	PassageMalacca:     "Malacca",
	PassageSunda:       "Sunda",
	PassageChili:       "Magellan Strait",
	PassageSouthAfrica: "Cape of Good Hope",
	PassageBering:      "Bering Strait",
	PassageDardanelles: "Dardanelles",
	PassageVolgaDon:    "Volga-Don Canal",
	PassageKiel:        "Kiel Canal",
}

// passageBit returns the bitmask bit for a recognized passage identifier (case-insensitive), or 0.
func passageBit(name string) uint16 {
	if bit, ok := passageBits[name]; ok {
		return bit
	}
	return passageBits[strings.ToLower(strings.TrimSpace(name))]
}

func restrictionsMask(restrictions map[string]struct{}) uint16 {
	var mask uint16
	for r := range restrictions {
		mask |= passageBit(r)
	}
	return mask
}

// ValidPassages returns a slice copy of all recognized passage identifiers.
func ValidPassages() []string {
	out := make([]string, len(allPassagesOrdered))
	copy(out, allPassagesOrdered)
	return out
}

// IsValidPassage reports whether passage is a recognized passage identifier (case-insensitive).
func IsValidPassage(passage string) bool {
	return passageBit(passage) != 0
}

// PassageDisplayName returns the human-readable display name for a recognized passage identifier.
func PassageDisplayName(passage string) (string, error) {
	trimmed := strings.TrimSpace(passage)
	if trimmed == "" {
		return "", argErrorf("passage identifier cannot be blank")
	}
	if name, ok := passageDisplayNames[strings.ToLower(trimmed)]; ok {
		return name, nil
	}
	return "", argErrorf("Unknown passage identifier '%s'.", passage)
}

// FilterValidPassages returns deduplicated, lower-case recognized passage identifiers from candidates.
func FilterValidPassages(candidates []string) []string {
	if len(candidates) == 0 {
		return []string{}
	}
	var seen uint16
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		norm := strings.ToLower(strings.TrimSpace(c))
		if norm == "" {
			continue
		}
		bit, ok := passageBits[norm]
		if !ok || seen&bit != 0 {
			continue
		}
		seen |= bit
		out = append(out, norm)
	}
	return out
}
