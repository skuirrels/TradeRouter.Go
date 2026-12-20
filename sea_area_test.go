package traderouter

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Supply Chain Intelligence sampled each path every 5 km against the polygons; the change request allows ±25 km.
const b2AcceptanceToleranceKm = 25.0

var b2AllSeaAreaConstants = []string{
	SeaAreaRedSea,
	SeaAreaGulfOfAden,
	SeaAreaArabianSea,
	SeaAreaGulfOfOman,
	SeaAreaPersianGulf,
	SeaAreaLaccadiveSea,
	SeaAreaBayOfBengal,
	SeaAreaAndamanSea,
	SeaAreaStraitOfMalacca,
	SeaAreaStraitOfSingapore,
	SeaAreaJavaSea,
	SeaAreaSouthChinaSea,
	SeaAreaGulfOfThailand,
	SeaAreaTaiwanStrait,
	SeaAreaEastChinaSea,
	SeaAreaYellowSea,
	SeaAreaBoHai,
	SeaAreaKoreaStrait,
	SeaAreaSeaOfJapan,
	SeaAreaPhilippineSea,
	SeaAreaMediterraneanSea,
	SeaAreaAegeanSea,
	SeaAreaBlackSea,
	SeaAreaCaspianSea,
	SeaAreaStraitOfGibraltar,
	SeaAreaNorthSea,
	SeaAreaEnglishChannel,
	SeaAreaBalticSea,
	SeaAreaBayOfBiscay,
	SeaAreaGulfOfGuinea,
	SeaAreaCaribbeanSea,
	SeaAreaGulfOfMexico,
	SeaAreaStraitsOfFlorida,
	SeaAreaMozambiqueChannel,
	SeaAreaCoralSea,
	SeaAreaTasmanSea,
	SeaAreaNorthAtlanticOcean,
	SeaAreaSouthAtlanticOcean,
	SeaAreaNorthPacificOcean,
	SeaAreaSouthPacificOcean,
	SeaAreaIndianOcean,
	SeaAreaArcticOcean,
	SeaAreaSouthernOcean,
}

type b2ExpectedSeaArea struct {
	id      string
	enterKm float64
	exitKm  float64
}

type b2AcceptanceRoute struct {
	origin           string
	destination      string
	expectedPassages []string
	expectedAreas    []b2ExpectedSeaArea
}

var b2AcceptanceRoutes = []b2AcceptanceRoute{
	{
		origin:           "SAJED",
		destination:      "PKKHI",
		expectedPassages: []string{PassageBabalmandab},
		expectedAreas: []b2ExpectedSeaArea{
			{SeaAreaRedSea, 10, 1157},
			{SeaAreaGulfOfAden, 1162, 2093},
			{SeaAreaArabianSea, 2098, 4114},
		},
	},
	{
		origin:           "SGSIN",
		destination:      "NLRTM",
		expectedPassages: []string{PassageMalacca, PassageBabalmandab, PassageSuez, PassageGibraltar},
		expectedAreas: []b2ExpectedSeaArea{
			{SeaAreaStraitOfSingapore, 4, 52},
			{SeaAreaStraitOfMalacca, 57, 1081},
			{SeaAreaAndamanSea, 1086, 1267},
			{SeaAreaBayOfBengal, 1272, 1898},
			{SeaAreaIndianOcean, 1903, 2854},
			{SeaAreaLaccadiveSea, 2859, 3771},
			{SeaAreaArabianSea, 3776, 6119},
			{SeaAreaGulfOfAden, 6124, 6994},
			{SeaAreaRedSea, 6999, 8928},
			{SeaAreaMediterraneanSea, 9394, 12628},
			{SeaAreaNorthAtlanticOcean, 12973, 14624},
			{SeaAreaBayOfBiscay, 14629, 14685},
			{SeaAreaEnglishChannel, 14690, 15285},
			{SeaAreaNorthSea, 15291, 15497},
		},
	},
	{
		origin:           "CNSHA",
		destination:      "USLAX",
		expectedPassages: []string{},
		expectedAreas: []b2ExpectedSeaArea{
			{SeaAreaEastChinaSea, 71, 468},
			{SeaAreaYellowSea, 474, 578},
			{SeaAreaKoreaStrait, 584, 993},
			{SeaAreaSeaOfJapan, 998, 2072},
			{SeaAreaNorthPacificOcean, 2314, 10693},
		},
	},
	{
		// One North Atlantic entry, merged across the unlisted Sargasso Sea hole.
		origin:           "USHOU",
		destination:      "BEANR",
		expectedPassages: []string{},
		expectedAreas: []b2ExpectedSeaArea{
			{SeaAreaGulfOfMexico, 34, 1711},
			{SeaAreaStraitsOfFlorida, 1713, 1896},
			{SeaAreaNorthAtlanticOcean, 1902, 8538},
			{SeaAreaEnglishChannel, 8544, 9149},
			{SeaAreaNorthSea, 9154, 9346},
		},
	},
	{
		// The change request lists only the Bosporus; the route also passes the Dardanelles, tagged since 2.0.0.
		origin:           "TRIST",
		destination:      "EGPSD",
		expectedPassages: []string{PassageBosporus, PassageDardanelles},
		expectedAreas: []b2ExpectedSeaArea{
			{SeaAreaAegeanSea, 270, 672},
			{SeaAreaMediterraneanSea, 797, 1472},
		},
	},
}

func b2HashNeID(id string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return int64(h.Sum64())
}

func b2Area(id string, rings ...[]float64) seaAreaInput {
	return seaAreaInput{
		info:  SeaAreaInfo{ID: id, Name: id, Wikidata: "Q1", NeID: b2HashNeID(id)},
		rings: rings,
	}
}

func b2Square(minX, minY, maxX, maxY float64) []float64 {
	return []float64{minX, minY, maxX, minY, maxX, maxY, minX, maxY, minX, minY}
}

func b2NewSeaAreaIndex(t *testing.T, inputs ...seaAreaInput) *seaAreaIndex {
	t.Helper()
	idx, err := newSeaAreaIndex(inputs)
	if err != nil {
		t.Fatalf("newSeaAreaIndex error: %v", err)
	}
	return idx
}

func b2SeaAreaIDs(areas []SeaAreaTraversal) []string {
	ids := make([]string, len(areas))
	for i, a := range areas {
		ids[i] = a.ID
	}
	return ids
}

func TestSeaArea_Catalogue_HoldsEveryConstantOnce(t *testing.T) {
	catalogue, err := SeaAreaCatalogue()
	if err != nil {
		t.Fatalf("SeaAreaCatalogue error: %v", err)
	}
	if len(catalogue) != 43 {
		t.Fatalf("len(SeaAreaCatalogue) = %d, want 43", len(catalogue))
	}

	catIDs := make([]string, len(catalogue))
	seenNeIDs := make(map[int64]bool, len(catalogue))
	for i, area := range catalogue {
		catIDs[i] = area.ID
		if seenNeIDs[area.NeID] {
			t.Fatalf("duplicate NeID %d in catalogue", area.NeID)
		}
		seenNeIDs[area.NeID] = true
	}
	b2AssertStringSliceEquivalent(t, catIDs, b2AllSeaAreaConstants, "SeaAreaCatalogue IDs")

	validAreas, err := ValidSeaAreas()
	if err != nil {
		t.Fatalf("ValidSeaAreas error: %v", err)
	}
	b2AssertStringSetEquivalent(t, validAreas, b2AllSeaAreaConstants, "ValidSeaAreas")
}

func TestSeaArea_Catalogue_IdsAreLowerSnakeCaseEnglishNames(t *testing.T) {
	catalogue, err := SeaAreaCatalogue()
	if err != nil {
		t.Fatalf("SeaAreaCatalogue error: %v", err)
	}
	wikidataRe := regexp.MustCompile(`^Q[0-9]+$`)
	for _, area := range catalogue {
		wantID := strings.ReplaceAll(strings.ToLower(area.Name), " ", "_")
		if area.ID != wantID {
			t.Fatalf("area %q ID = %q, want %q", area.Name, area.ID, wantID)
		}
		if !wikidataRe.MatchString(area.Wikidata) {
			t.Fatalf("area %q Wikidata = %q, want ^Q[0-9]+$", area.ID, area.Wikidata)
		}
	}
}

func TestSeaArea_Get_ReturnsCatalogueEntryAndRejectsUnknownIds(t *testing.T) {
	redSea, err := GetSeaArea("RED_SEA")
	if err != nil {
		t.Fatalf("GetSeaArea(RED_SEA) error: %v", err)
	}
	want := SeaAreaInfo{ID: SeaAreaRedSea, Name: "Red Sea", Wikidata: "Q23406", NeID: 1159115521}
	if redSea != want {
		t.Fatalf("GetSeaArea(RED_SEA) = %+v, want %+v", redSea, want)
	}

	_, err = GetSeaArea("sargasso_sea")
	assertErrIs(t, err, ErrInvalidArgument, "")
}

func TestSeaArea_AcceptanceRoute_ReportsSeaAreasAndPassages(t *testing.T) {
	for _, tc := range b2AcceptanceRoutes {
		t.Run(fmt.Sprintf("%s_%s", tc.origin, tc.destination), func(t *testing.T) {
			opts := NewOptions()
			opts.AppendOriginDestination = true
			opts.ReturnPassages = true
			opts.ReturnSeaAreas = true

			route, err := DefaultEngine().CalculateRouteByCode(tc.origin, tc.destination, opts)
			if err != nil {
				t.Fatalf("CalculateRouteByCode(%s, %s) error: %v", tc.origin, tc.destination, err)
			}
			if route.Properties.TraversedPassages == nil {
				t.Fatalf("expected non-nil TraversedPassages")
			}
			b2AssertStringSliceEquivalent(t, *route.Properties.TraversedPassages, tc.expectedPassages, "TraversedPassages")

			if route.Properties.TraversedSeaAreas == nil {
				t.Fatalf("expected non-nil TraversedSeaAreas")
			}
			areas := *route.Properties.TraversedSeaAreas
			wantIDs := make([]string, len(tc.expectedAreas))
			for i, e := range tc.expectedAreas {
				wantIDs[i] = e.id
			}
			gotIDs := b2SeaAreaIDs(areas)
			if !slices.Equal(gotIDs, wantIDs) {
				t.Fatalf("sea area IDs = %v, want %v", gotIDs, wantIDs)
			}

			for i, exp := range tc.expectedAreas {
				almostEqual(t, areas[i].EnterKm, exp.enterKm, b2AcceptanceToleranceKm, areas[i].ID+" entry")
				almostEqual(t, areas[i].ExitKm, exp.exitKm, b2AcceptanceToleranceKm, areas[i].ID+" exit")
				info, err := GetSeaArea(areas[i].ID)
				if err != nil {
					t.Fatalf("GetSeaArea(%q) error: %v", areas[i].ID, err)
				}
				if areas[i].Name != info.Name {
					t.Fatalf("area[%d].Name = %q, want %q", i, areas[i].Name, info.Name)
				}
				if areas[i].Wikidata != info.Wikidata {
					t.Fatalf("area[%d].Wikidata = %q, want %q", i, areas[i].Wikidata, info.Wikidata)
				}
			}

			lastExit := areas[len(areas)-1].ExitKm
			if lastExit > route.Properties.Length+1e-6 {
				t.Fatalf("last exit %v > route length %v + 1e-6", lastExit, route.Properties.Length)
			}
		})
	}
}

func TestSeaArea_CaspianRoute_StaysInsideTheCaspianSea(t *testing.T) {
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnSeaAreas = true

	route, err := DefaultEngine().CalculateRouteByCode("AZBAK", "KZAAU", opts) // Baku to Aktau
	if err != nil {
		t.Fatalf("CalculateRouteByCode error: %v", err)
	}
	if route.Properties.TraversedSeaAreas == nil {
		t.Fatalf("expected non-nil TraversedSeaAreas")
	}
	areas := *route.Properties.TraversedSeaAreas
	if len(areas) != 1 {
		t.Fatalf("expected single traversed sea area, got %+v", areas)
	}
	area := areas[0]
	if area.ID != SeaAreaCaspianSea {
		t.Fatalf("ID = %q, want %q", area.ID, SeaAreaCaspianSea)
	}
	if area.Name != "Caspian Sea" {
		t.Fatalf("Name = %q, want %q", area.Name, "Caspian Sea")
	}
	if area.Wikidata != "Q5484" {
		t.Fatalf("Wikidata = %q, want %q", area.Wikidata, "Q5484")
	}
	if area.EnterKm >= 15.0 {
		t.Fatalf("EnterKm = %v, want < 15.0", area.EnterKm)
	}
	if area.ExitKm < route.Properties.Length-15.0 || area.ExitKm > route.Properties.Length {
		t.Fatalf("ExitKm = %v, want in [%v, %v]", area.ExitKm, route.Properties.Length-15.0, route.Properties.Length)
	}
}

func TestSeaArea_CaspianRoute_LeavesForTheBlackSeaOverTheVolgaDonLink(t *testing.T) {
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnPassages = true
	opts.ReturnSeaAreas = true

	route, err := DefaultEngine().CalculateRouteByCode("AZBAK", "RUNVS", opts) // Baku to Novorossiysk
	if err != nil {
		t.Fatalf("CalculateRouteByCode error: %v", err)
	}

	// The lanes from Astrakhan to the Sea of Azov cross no listed area, and the Sea of Azov is not listed either.
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	b2AssertStringSliceEquivalent(t, *route.Properties.TraversedPassages, []string{PassageVolgaDon}, "AZBAK->RUNVS passages")

	if route.Properties.TraversedSeaAreas == nil {
		t.Fatalf("expected non-nil TraversedSeaAreas")
	}
	areas := *route.Properties.TraversedSeaAreas
	wantIDs := []string{SeaAreaCaspianSea, SeaAreaBlackSea}
	if gotIDs := b2SeaAreaIDs(areas); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("sea area IDs = %v, want %v", gotIDs, wantIDs)
	}
	almostEqual(t, areas[0].ExitKm, 764, 5.0, "Caspian exit")
	almostEqual(t, areas[1].EnterKm, 2071, 5.0, "Black Sea enter")
}

func TestSeaArea_AntimeridianRoute_GivesSameAreasWithAndWithoutTheMultiLineStringSplit(t *testing.T) {
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnSeaAreas = true

	route, err := DefaultEngine().CalculateRouteByCode("CNSHA", "USLAX", opts)
	if err != nil {
		t.Fatalf("CalculateRouteByCode error: %v", err)
	}
	split, ok := route.Geometry.(*MultiLineString)
	if !ok {
		t.Fatalf("expected *MultiLineString geometry, got %T", route.Geometry)
	}

	var splitCoords []Coordinate
	for _, segment := range split.Coordinates {
		for _, pos := range segment {
			c, err := CoordinateFromSlice(pos[:])
			if err != nil {
				t.Fatalf("CoordinateFromSlice error: %v", err)
			}
			splitCoords = append(splitCoords, c)
		}
	}

	idx, err := getDefaultSeaAreaIndex()
	if err != nil {
		t.Fatalf("getDefaultSeaAreaIndex error: %v", err)
	}
	fromSplit := idx.traverse(splitCoords)
	continuous := *route.Properties.TraversedSeaAreas

	if gotIDs, wantIDs := b2SeaAreaIDs(fromSplit), b2SeaAreaIDs(continuous); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("split IDs %v != continuous IDs %v", gotIDs, wantIDs)
	}
	for i := range continuous {
		// The split adds a vertex on the antimeridian, a few kilometres off the great circle.
		almostEqual(t, fromSplit[i].EnterKm, continuous[i].EnterKm, 5.0, continuous[i].ID+" enter")
		almostEqual(t, fromSplit[i].ExitKm, continuous[i].ExitKm, 5.0, continuous[i].ID+" exit")
	}
}

func TestSeaArea_Facade_KeepsThe200SignatureForCompiledCallers(t *testing.T) {
	// Go exposes the options-based facade Calculate(Coordinate, Coordinate, *Options) (*Feature, error)
	// rather than C#'s 11-parameter positional overload; verify signature stability and default ReturnSeaAreas=false.
	var calcFn func(Coordinate, Coordinate, *Options) (*Feature, error) = Calculate

	opts := NewOptions()
	opts.Units = UnitKm
	opts.SpeedKnots = 16.0
	opts.AppendOriginDestination = false
	opts.IncludePorts = false
	opts.PortParameters = nil
	opts.ReturnPassages = false
	opts.Algorithm = "dijkstra"
	opts.AllowNorthwest = false

	route, err := calcFn(Coordinate{Longitude: 39.17, Latitude: 21.48}, Coordinate{Longitude: 66.98, Latitude: 24.84}, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Properties.TraversedSeaAreas != nil {
		t.Fatalf("expected nil TraversedSeaAreas when ReturnSeaAreas is false, got %v", *route.Properties.TraversedSeaAreas)
	}
}

func TestSeaArea_ReturnSeaAreasOff_LeavesRouteOutputUnchanged(t *testing.T) {
	byDefault, err := DefaultEngine().CalculateRouteByCode("SGSIN", "NLRTM", nil)
	if err != nil {
		t.Fatalf("CalculateRouteByCode default error: %v", err)
	}

	offOpts := NewOptions()
	offOpts.ReturnSeaAreas = false
	switchedOff, err := DefaultEngine().CalculateRouteByCode("SGSIN", "NLRTM", offOpts)
	if err != nil {
		t.Fatalf("CalculateRouteByCode switchedOff error: %v", err)
	}

	if switchedOff.Properties.TraversedSeaAreas != nil {
		t.Fatalf("expected nil TraversedSeaAreas, got %v", *switchedOff.Properties.TraversedSeaAreas)
	}
	byDefaultJSON, err := byDefault.ToJSON(false)
	if err != nil {
		t.Fatalf("byDefault.ToJSON error: %v", err)
	}
	switchedOffJSON, err := switchedOff.ToJSON(false)
	if err != nil {
		t.Fatalf("switchedOff.ToJSON error: %v", err)
	}
	if switchedOffJSON != byDefaultJSON {
		t.Fatalf("ReturnSeaAreas=false JSON differs from default JSON")
	}
	if strings.Contains(switchedOffJSON, "traversed_sea_areas") {
		t.Fatalf("expected JSON not to contain traversed_sea_areas")
	}
}

func TestSeaArea_SeaAreaDistances_StayInKilometresWhateverTheRouteUnits(t *testing.T) {
	kmOpts := NewOptions()
	kmOpts.ReturnSeaAreas = true
	km, err := DefaultEngine().CalculateRouteByCode("SAJED", "PKKHI", kmOpts)
	if err != nil {
		t.Fatalf("CalculateRouteByCode km error: %v", err)
	}

	nautOpts := NewOptions()
	nautOpts.ReturnSeaAreas = true
	nautOpts.Units = UnitNauticalMiles
	naut, err := DefaultEngine().CalculateRouteByCode("SAJED", "PKKHI", nautOpts)
	if err != nil {
		t.Fatalf("CalculateRouteByCode naut error: %v", err)
	}

	if naut.Properties.TraversedSeaAreas == nil || km.Properties.TraversedSeaAreas == nil {
		t.Fatalf("expected non-nil TraversedSeaAreas")
	}
	if !slices.Equal(*naut.Properties.TraversedSeaAreas, *km.Properties.TraversedSeaAreas) {
		t.Fatalf("naut sea areas %+v != km sea areas %+v", *naut.Properties.TraversedSeaAreas, *km.Properties.TraversedSeaAreas)
	}
	// Karachi's port position lies just outside the Arabian Sea polygon, so the last exit falls short of the end.
	areas := *naut.Properties.TraversedSeaAreas
	lastExit := areas[len(areas)-1].ExitKm
	if lastExit < km.Properties.Length-5.0 || lastExit > km.Properties.Length {
		t.Fatalf("last exit = %v, want in [%v, %v]", lastExit, km.Properties.Length-5.0, km.Properties.Length)
	}
}

func TestSeaArea_MovementSeaLeg_CountsSeaAreasFromTheStartOfTheLeg(t *testing.T) {
	opts := NewOptions()
	opts.ReturnSeaAreas = true
	opts.Units = UnitNauticalMiles

	result, err := CalculateMovementText(
		"Pickup GBLGW to Port GBFXT Road\nPort GBFXT to Port CNSHG Sea",
		nil,
		opts,
		nil,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("CalculateMovementText error: %v", err)
	}

	if result.Legs[0].Feature.Properties.TraversedSeaAreas != nil {
		t.Fatalf("expected road leg TraversedSeaAreas to be nil, got %v", *result.Legs[0].Feature.Properties.TraversedSeaAreas)
	}
	sea := result.Legs[1].Feature.Properties
	if sea.TraversedSeaAreas == nil {
		t.Fatalf("expected sea leg TraversedSeaAreas to be non-nil")
	}
	areas := *sea.TraversedSeaAreas
	if len(areas) == 0 {
		t.Fatalf("expected non-empty sea leg TraversedSeaAreas")
	}
	if areas[0].ID != SeaAreaNorthSea {
		t.Fatalf("first sea area = %q, want %q", areas[0].ID, SeaAreaNorthSea)
	}
	if areas[0].EnterKm >= 50.0 {
		t.Fatalf("first sea area EnterKm = %v, want < 50.0", areas[0].EnterKm)
	}
	last := areas[len(areas)-1]
	if last.ID != SeaAreaEastChinaSea {
		t.Fatalf("last sea area = %q, want %q", last.ID, SeaAreaEastChinaSea)
	}
	legKm := sea.Length * 1.852
	if last.ExitKm < legKm-100.0 || last.ExitKm > legKm+0.001 {
		t.Fatalf("last sea area ExitKm = %v, want in [%v, %v]", last.ExitKm, legKm-100.0, legKm+0.001)
	}
}

func TestSeaArea_Traverse_MergesAReturnThroughAnUnlistedHole(t *testing.T) {
	index := b2NewSeaAreaIndex(t, b2Area("ocean", b2Square(0, 0, 10, 10), b2Square(4, 4, 6, 6)))

	areas := index.traverse([]Coordinate{{1, 5}, {9, 5}})

	if len(areas) != 1 {
		t.Fatalf("expected single merged area, got %+v", areas)
	}
	if areas[0].EnterKm != 0.0 {
		t.Fatalf("EnterKm = %v, want 0.0", areas[0].EnterKm)
	}
	wantKm, err := DistanceKm(Coordinate{1, 5}, Coordinate{9, 5})
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	almostEqual(t, areas[0].ExitKm, wantKm, 1e-6, "merged ExitKm")
}

func TestSeaArea_Traverse_ListsAReturnSeparatelyWhenAnotherListedAreaLiesBetween(t *testing.T) {
	index := b2NewSeaAreaIndex(t,
		b2Area("ocean", b2Square(0, 0, 10, 10), b2Square(4, 4, 6, 6)),
		b2Area("sea", b2Square(4, 4, 6, 6)),
	)

	areas := index.traverse([]Coordinate{{1, 5}, {9, 5}})

	wantIDs := []string{"ocean", "sea", "ocean"}
	if gotIDs := b2SeaAreaIDs(areas); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("IDs = %v, want %v", gotIDs, wantIDs)
	}
	almostEqual(t, areas[0].ExitKm, areas[1].EnterKm, 1e-6, "ocean[0].ExitKm == sea.EnterKm")
	almostEqual(t, areas[1].ExitKm, areas[2].EnterKm, 1e-6, "sea.ExitKm == ocean[2].EnterKm")
	wantSeaExit, err := DistanceKm(Coordinate{1, 5}, Coordinate{6, 5})
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	almostEqual(t, areas[1].ExitKm, wantSeaExit, 0.05, "sea.ExitKm")
}

func TestSeaArea_Traverse_ListsAReturnSeparatelyWhenAnOverlappingAreaSpansTheGap(t *testing.T) {
	// The route is already inside "sea" when it leaves "ocean" for the hole, and still inside it on return.
	index := b2NewSeaAreaIndex(t,
		b2Area("ocean", b2Square(0, 0, 10, 10), b2Square(4, 4, 6, 6)),
		b2Area("sea", b2Square(3, 4, 7, 6)),
	)

	areas := index.traverse([]Coordinate{{1, 5}, {9, 5}})

	wantIDs := []string{"ocean", "sea", "ocean"}
	if gotIDs := b2SeaAreaIDs(areas); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("IDs = %v, want %v", gotIDs, wantIDs)
	}
}

func TestSeaArea_Traverse_ListsEveryOverlappingAreaAndIgnoresUnlistedWater(t *testing.T) {
	index := b2NewSeaAreaIndex(t,
		b2Area("wide", b2Square(0, 0, 10, 10)),
		b2Area("narrow", b2Square(3, -5, 7, 15)),
	)

	areas := index.traverse([]Coordinate{{-5, 5}, {15, 5}})

	wantIDs := []string{"wide", "narrow"}
	if gotIDs := b2SeaAreaIDs(areas); !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("IDs = %v, want %v", gotIDs, wantIDs)
	}
	wantWideEnter, err := DistanceKm(Coordinate{-5, 5}, Coordinate{0, 5})
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	wantNarrowEnter, err := DistanceKm(Coordinate{-5, 5}, Coordinate{3, 5})
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	almostEqual(t, areas[0].EnterKm, wantWideEnter, 0.05, "wide.EnterKm")
	almostEqual(t, areas[1].EnterKm, wantNarrowEnter, 0.05, "narrow.EnterKm")
	if areas[1].ExitKm >= areas[0].ExitKm {
		t.Fatalf("narrow.ExitKm (%v) should be < wide.ExitKm (%v)", areas[1].ExitKm, areas[0].ExitKm)
	}

	unlisted := index.traverse([]Coordinate{{20, 20}, {25, 25}})
	if len(unlisted) != 0 {
		t.Fatalf("expected empty traversal in unlisted water, got %+v", unlisted)
	}
}

func TestSeaArea_Traverse_FollowsAnAreaSplitAtTheAntimeridianAsOneEntry(t *testing.T) {
	index := b2NewSeaAreaIndex(t, b2Area("pacific", b2Square(170, 0, 180, 10), b2Square(-180, 0, -170, 10)))

	continuous := index.traverse([]Coordinate{{175, 5}, {185, 5}})
	wrapped := index.traverse([]Coordinate{{175, 5}, {-175, 5}})

	lengthKm, err := DistanceKm(Coordinate{175, 5}, Coordinate{-175, 5})
	if err != nil {
		t.Fatalf("DistanceKm error: %v", err)
	}
	if len(continuous) != 1 {
		t.Fatalf("expected single continuous entry, got %+v", continuous)
	}
	almostEqual(t, continuous[0].ExitKm, lengthKm, 1e-6, "continuous.ExitKm")
	if len(wrapped) != 1 {
		t.Fatalf("expected single wrapped entry, got %+v", wrapped)
	}
	almostEqual(t, wrapped[0].ExitKm, lengthKm, 1e-6, "wrapped.ExitKm")
	if wrapped[0].EnterKm != 0.0 {
		t.Fatalf("wrapped[0].EnterKm = %v, want 0.0", wrapped[0].EnterKm)
	}
}
