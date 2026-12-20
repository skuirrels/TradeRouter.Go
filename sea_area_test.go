package traderouter

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestSeaAreaCatalogue(t *testing.T) {
	cat, err := SeaAreaCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	if len(cat) != 43 {
		t.Fatalf("expected 43 sea areas, got %d", len(cat))
	}
	wikidataRe := regexp.MustCompile(`^Q[0-9]+$`)
	seenNeID := make(map[int64]bool, len(cat))
	for _, a := range cat {
		wantID := strings.ReplaceAll(strings.ToLower(a.Name), " ", "_")
		if a.ID != wantID {
			t.Fatalf("area %q id = %q, want %q", a.Name, a.ID, wantID)
		}
		if !wikidataRe.MatchString(a.Wikidata) {
			t.Fatalf("bad wikidata %q for %s", a.Wikidata, a.ID)
		}
		if seenNeID[a.NeID] {
			t.Fatalf("duplicate ne_id %d", a.NeID)
		}
		seenNeID[a.NeID] = true
	}

	redSea, err := GetSeaArea("RED_SEA")
	if err != nil || redSea != (SeaAreaInfo{ID: SeaAreaRedSea, Name: "Red Sea", Wikidata: "Q23406", NeID: 1159115521}) {
		t.Fatalf("unexpected GetSeaArea(RED_SEA): %+v err=%v", redSea, err)
	}
	if _, err := GetSeaArea("sargasso_sea"); err == nil {
		t.Fatalf("expected unknown sea area error")
	}
}

func TestSeaAreaAcceptanceRoutes(t *testing.T) {
	const tol = 25.0
	type exp struct {
		id    string
		enter float64
		exit  float64
	}
	cases := []struct {
		from, to string
		passages []string
		areas    []exp
	}{
		{
			"SAJED", "PKKHI", []string{PassageBabalmandab},
			[]exp{{SeaAreaRedSea, 10, 1157}, {SeaAreaGulfOfAden, 1162, 2093}, {SeaAreaArabianSea, 2098, 4114}},
		},
		{
			"SGSIN", "NLRTM", []string{PassageMalacca, PassageBabalmandab, PassageSuez, PassageGibraltar},
			[]exp{
				{SeaAreaStraitOfSingapore, 4, 52}, {SeaAreaStraitOfMalacca, 57, 1081}, {SeaAreaAndamanSea, 1086, 1267},
				{SeaAreaBayOfBengal, 1272, 1898}, {SeaAreaIndianOcean, 1903, 2854}, {SeaAreaLaccadiveSea, 2859, 3771},
				{SeaAreaArabianSea, 3776, 6119}, {SeaAreaGulfOfAden, 6124, 6994}, {SeaAreaRedSea, 6999, 8928},
				{SeaAreaMediterraneanSea, 9394, 12628}, {SeaAreaNorthAtlanticOcean, 12973, 14624},
				{SeaAreaBayOfBiscay, 14629, 14685}, {SeaAreaEnglishChannel, 14690, 15285}, {SeaAreaNorthSea, 15291, 15497},
			},
		},
		{
			"CNSHA", "USLAX", nil,
			[]exp{
				{SeaAreaEastChinaSea, 71, 468}, {SeaAreaYellowSea, 474, 578}, {SeaAreaKoreaStrait, 584, 993},
				{SeaAreaSeaOfJapan, 998, 2072}, {SeaAreaNorthPacificOcean, 2314, 10693},
			},
		},
		{
			"USHOU", "BEANR", nil,
			[]exp{
				{SeaAreaGulfOfMexico, 34, 1711}, {SeaAreaStraitsOfFlorida, 1713, 1896}, {SeaAreaNorthAtlanticOcean, 1902, 8538},
				{SeaAreaEnglishChannel, 8544, 9149}, {SeaAreaNorthSea, 9154, 9346},
			},
		},
		{
			"TRIST", "EGPSD", []string{PassageBosporus, PassageDardanelles},
			[]exp{{SeaAreaAegeanSea, 270, 672}, {SeaAreaMediterraneanSea, 797, 1472}},
		},
	}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnPassages = true
	opts.ReturnSeaAreas = true
	for _, tc := range cases {
		route, err := CalculateByCode(tc.from, tc.to, opts)
		if err != nil {
			t.Fatalf("%s->%s error: %v", tc.from, tc.to, err)
		}
		gotAreas := *route.Properties.TraversedSeaAreas
		if len(gotAreas) != len(tc.areas) {
			t.Fatalf("%s->%s got %d areas (%+v), want %d", tc.from, tc.to, len(gotAreas), gotAreas, len(tc.areas))
		}
		for i, want := range tc.areas {
			if gotAreas[i].ID != want.id {
				t.Fatalf("%s->%s area[%d] = %q, want %q", tc.from, tc.to, i, gotAreas[i].ID, want.id)
			}
			almostEqual(t, gotAreas[i].EnterKm, want.enter, tol, tc.from+"->"+tc.to+" "+want.id+" enter")
			almostEqual(t, gotAreas[i].ExitKm, want.exit, tol, tc.from+"->"+tc.to+" "+want.id+" exit")
		}
		if gotAreas[len(gotAreas)-1].ExitKm > route.Properties.Length+1e-6 {
			t.Fatalf("%s->%s exit > total length", tc.from, tc.to)
		}
		for _, p := range tc.passages {
			if !slices.Contains(*route.Properties.TraversedPassages, p) {
				t.Fatalf("%s->%s missing passage %s in %v", tc.from, tc.to, p, *route.Properties.TraversedPassages)
			}
		}
	}
}

func TestSeaAreaSyntheticAndCaspian(t *testing.T) {
	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnPassages = true
	opts.ReturnSeaAreas = true

	caspian, err := CalculateByCode("AZBAK", "KZAAU", opts)
	if err != nil {
		t.Fatal(err)
	}
	ca := *caspian.Properties.TraversedSeaAreas
	if len(ca) != 1 || ca[0].ID != SeaAreaCaspianSea || ca[0].Wikidata != "Q5484" {
		t.Fatalf("unexpected Caspian areas: %+v", ca)
	}

	bakuNvs, err := CalculateByCode("AZBAK", "RUNVS", opts)
	if err != nil {
		t.Fatal(err)
	}
	bn := *bakuNvs.Properties.TraversedSeaAreas
	if len(bn) != 2 || bn[0].ID != SeaAreaCaspianSea || bn[1].ID != SeaAreaBlackSea {
		t.Fatalf("unexpected Baku-Novorossiysk areas: %+v", bn)
	}
	almostEqual(t, bn[0].ExitKm, 764, 5.0, "Caspian exit")
	almostEqual(t, bn[1].EnterKm, 2071, 5.0, "Black Sea enter")

	// Units stay km even when route units are nautical miles
	optsKm := NewOptions()
	optsKm.ReturnSeaAreas = true
	optsNm := NewOptions()
	optsNm.ReturnSeaAreas = true
	optsNm.Units = UnitNauticalMiles
	rKm, _ := CalculateByCode("SAJED", "PKKHI", optsKm)
	rNm, _ := CalculateByCode("SAJED", "PKKHI", optsNm)
	if !slices.Equal(*rKm.Properties.TraversedSeaAreas, *rNm.Properties.TraversedSeaAreas) {
		t.Fatalf("sea area distances must stay km regardless of route units")
	}

	// Synthetic hole merging
	square := func(minX, minY, maxX, maxY float64) []float64 {
		return []float64{minX, minY, maxX, minY, maxX, maxY, minX, maxY, minX, minY}
	}
	idx, err := newSeaAreaIndex([]seaAreaInput{
		{info: SeaAreaInfo{ID: "ocean", Name: "ocean", Wikidata: "Q1", NeID: 1}, rings: [][]float64{square(0, 0, 10, 10), square(4, 4, 6, 6)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	merged := idx.traverse([]Coordinate{{1, 5}, {9, 5}})
	if len(merged) != 1 {
		t.Fatalf("expected unlisted hole merge, got %+v", merged)
	}
	wantDist, _ := DistanceKm(Coordinate{1, 5}, Coordinate{9, 5})
	almostEqual(t, merged[0].ExitKm, wantDist, 1e-6, "merged hole exit")

	// Listed area in hole splits visit
	idx2, _ := newSeaAreaIndex([]seaAreaInput{
		{info: SeaAreaInfo{ID: "ocean", Name: "ocean", Wikidata: "Q1", NeID: 1}, rings: [][]float64{square(0, 0, 10, 10), square(4, 4, 6, 6)}},
		{info: SeaAreaInfo{ID: "sea", Name: "sea", Wikidata: "Q2", NeID: 2}, rings: [][]float64{square(4, 4, 6, 6)}},
	})
	split := idx2.traverse([]Coordinate{{1, 5}, {9, 5}})
	if len(split) != 3 || split[0].ID != "ocean" || split[1].ID != "sea" || split[2].ID != "ocean" {
		t.Fatalf("expected ocean,sea,ocean, got %+v", split)
	}

	// Off leaves output unchanged
	byDef, _ := CalculateByCode("SGSIN", "NLRTM", nil)
	offOpts := NewOptions()
	offOpts.ReturnSeaAreas = false
	off, _ := CalculateByCode("SGSIN", "NLRTM", offOpts)
	j1, _ := byDef.ToJSON(false)
	j2, _ := off.ToJSON(false)
	if j1 != j2 || strings.Contains(j2, "traversed_sea_areas") {
		t.Fatalf("ReturnSeaAreas=false changed output")
	}
}

func TestSeaNetworkAccessWarnings(t *testing.T) {
	res, err := CalculateMovementText("Port NLRTM to Port BRMAO Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := res.Legs[0].Feature.Properties.DistanceWarning
	if w == nil || !strings.Contains(*w, "BRMAO is ") || strings.Contains(*w, "NLRTM") {
		t.Fatalf("unexpected BRMAO warning: %v", w)
	}

	both, _ := CalculateMovementText("Port BRMAO to Port CUMOA Sea", nil, nil, nil, nil, nil)
	bw := both.Legs[0].Feature.Properties.DistanceWarning
	if bw == nil || !strings.HasPrefix(*bw, "BRMAO is ") || !strings.Contains(*bw, " and CUMOA is ") {
		t.Fatalf("unexpected dual warning: %v", bw)
	}

	clean, _ := CalculateMovementText("Port NLRTM to Port SGSIN Sea", nil, nil, nil, nil, nil)
	if clean.Legs[0].Feature.Properties.DistanceWarning != nil {
		t.Fatalf("expected no warning for well-connected ports")
	}

	optsHigh := NewOptions()
	optsHigh.NetworkAccessWarningKm = math.Inf(1)
	manaus := Coordinate{-60.0086, -3.144}
	rotterdam := Coordinate{4.0, 51.95}
	noWarn, _ := Calculate(manaus, rotterdam, optsHigh)
	if noWarn.Properties.DistanceWarning != nil {
		t.Fatalf("expected no warning with +Inf threshold")
	}

	sameNode, _ := Calculate(Coordinate{133.88, -23.70}, Coordinate{133.92, -23.70}, nil)
	if sameNode.Properties.DistanceWarning == nil || !strings.Contains(*sameNode.Properties.DistanceWarning, "Both ends snap to the same node") {
		t.Fatalf("expected single-node warning, got %v", sameNode.Properties.DistanceWarning)
	}
}
