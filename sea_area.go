package traderouter

import (
	"strings"
	"sync"
)

// Named sea-area identifiers drawn from Natural Earth 1:50m marine polygons.
const (
	SeaAreaRedSea             = "red_sea"
	SeaAreaGulfOfAden         = "gulf_of_aden"
	SeaAreaArabianSea         = "arabian_sea"
	SeaAreaGulfOfOman         = "gulf_of_oman"
	SeaAreaPersianGulf        = "persian_gulf"
	SeaAreaLaccadiveSea       = "laccadive_sea"
	SeaAreaBayOfBengal        = "bay_of_bengal"
	SeaAreaAndamanSea         = "andaman_sea"
	SeaAreaStraitOfMalacca    = "strait_of_malacca"
	SeaAreaStraitOfSingapore  = "strait_of_singapore"
	SeaAreaJavaSea            = "java_sea"
	SeaAreaSouthChinaSea      = "south_china_sea"
	SeaAreaGulfOfThailand     = "gulf_of_thailand"
	SeaAreaTaiwanStrait       = "taiwan_strait"
	SeaAreaEastChinaSea       = "east_china_sea"
	SeaAreaYellowSea          = "yellow_sea"
	SeaAreaBoHai              = "bo_hai"
	SeaAreaKoreaStrait        = "korea_strait"
	SeaAreaSeaOfJapan         = "sea_of_japan"
	SeaAreaPhilippineSea      = "philippine_sea"
	SeaAreaMediterraneanSea   = "mediterranean_sea"
	SeaAreaAegeanSea          = "aegean_sea"
	SeaAreaBlackSea           = "black_sea"
	SeaAreaCaspianSea         = "caspian_sea"
	SeaAreaStraitOfGibraltar  = "strait_of_gibraltar"
	SeaAreaNorthSea           = "north_sea"
	SeaAreaEnglishChannel     = "english_channel"
	SeaAreaBalticSea          = "baltic_sea"
	SeaAreaBayOfBiscay        = "bay_of_biscay"
	SeaAreaGulfOfGuinea       = "gulf_of_guinea"
	SeaAreaCaribbeanSea       = "caribbean_sea"
	SeaAreaGulfOfMexico       = "gulf_of_mexico"
	SeaAreaStraitsOfFlorida   = "straits_of_florida"
	SeaAreaMozambiqueChannel  = "mozambique_channel"
	SeaAreaCoralSea           = "coral_sea"
	SeaAreaTasmanSea          = "tasman_sea"
	SeaAreaNorthAtlanticOcean = "north_atlantic_ocean"
	SeaAreaSouthAtlanticOcean = "south_atlantic_ocean"
	SeaAreaNorthPacificOcean  = "north_pacific_ocean"
	SeaAreaSouthPacificOcean  = "south_pacific_ocean"
	SeaAreaIndianOcean        = "indian_ocean"
	SeaAreaArcticOcean        = "arctic_ocean"
	SeaAreaSouthernOcean      = "southern_ocean"
)

// SeaAreaInfo is a catalogue entry for a named sea area.
type SeaAreaInfo struct {
	ID       string
	Name     string
	Wikidata string
	NeID     int64
}

// SeaAreaTraversal describes one passage of a route through a named sea area.
type SeaAreaTraversal struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Wikidata string  `json:"wikidata"`
	EnterKm  float64 `json:"enter_km"`
	ExitKm   float64 `json:"exit_km"`
}

type seaAreaCatalogueState struct {
	list []SeaAreaInfo
	byID map[string]SeaAreaInfo
	ids  map[string]struct{}
	err  error
}

var (
	seaAreaCatalogueOnce sync.Once
	seaAreaCatalogueData seaAreaCatalogueState
)

func loadSeaAreaCatalogueState() *seaAreaCatalogueState {
	seaAreaCatalogueOnce.Do(func() {
		list, err := LoadSeaAreaCatalogue()
		if err != nil {
			seaAreaCatalogueData.err = err
			return
		}
		byID := make(map[string]SeaAreaInfo, len(list))
		ids := make(map[string]struct{}, len(list))
		for _, a := range list {
			k := strings.ToLower(a.ID)
			byID[k] = a
			ids[k] = struct{}{}
		}
		seaAreaCatalogueData = seaAreaCatalogueState{
			list: list,
			byID: byID,
			ids:  ids,
		}
	})
	return &seaAreaCatalogueData
}

// SeaAreaCatalogue returns all recognized sea areas in embedded selection order.
func SeaAreaCatalogue() ([]SeaAreaInfo, error) {
	st := loadSeaAreaCatalogueState()
	if st.err != nil {
		return nil, st.err
	}
	out := make([]SeaAreaInfo, len(st.list))
	copy(out, st.list)
	return out, nil
}

// ValidSeaAreas returns the set of all recognized sea-area identifiers.
func ValidSeaAreas() (map[string]struct{}, error) {
	st := loadSeaAreaCatalogueState()
	if st.err != nil {
		return nil, st.err
	}
	out := make(map[string]struct{}, len(st.ids))
	for k := range st.ids {
		out[k] = struct{}{}
	}
	return out, nil
}

// GetSeaArea returns the catalogue entry for a recognized sea-area identifier (case-insensitive).
func GetSeaArea(id string) (SeaAreaInfo, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return SeaAreaInfo{}, argErrorf("sea area identifier cannot be blank")
	}
	st := loadSeaAreaCatalogueState()
	if st.err != nil {
		return SeaAreaInfo{}, st.err
	}
	info, ok := st.byID[strings.ToLower(trimmed)]
	if !ok {
		return SeaAreaInfo{}, argErrorf("Unknown sea area identifier '%s'.", id)
	}
	return info, nil
}
