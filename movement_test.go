package traderouter

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	shanghaiMovementText = "Pickup GBLGW to Port GBFXT Road\nPort GBFXT to Port CNSHG Sea\nDelivery from port CNSHG to place CNSHZ Road"
	melbourneMovementText = "Pickup GBLGW to Port GBFXT Road\nPort GBFXT to Port SGSIN Sea\nPort SGSIN to Port AUMEL Sea\nDelivery from port AUMEL to place AUMRS Road"
)

func TestMovementParsingAndEndToEnd(t *testing.T) {
	legs, err := ParseMovement(shanghaiMovementText)
	if err != nil || len(legs) != 3 {
		t.Fatalf("ParseMovement failed: len=%d err=%v", len(legs), err)
	}
	if legs[0].Kind != LegPickup || legs[0].Mode != ModeRoad || legs[0].From.Code != "GBLGW" || legs[0].To.Code != "GBFXT" {
		t.Fatalf("unexpected leg[0]: %+v", legs[0])
	}
	if _, err := ParseMovement("Port GBFXT to Port SGSIN Sea\r\n\r\n\r\nthis is not a leg"); !errors.Is(err, ErrFormat) || !strings.HasPrefix(err.Error(), "Line 4") {
		t.Fatalf("expected Line 4 format error, got %v", err)
	}
	if _, err := ParseMovement("Port GBFXT to Port SGSIN Barge"); !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), "Barge") {
		t.Fatalf("expected unknown mode error, got %v", err)
	}

	synLegs, err := ParseMovement("pickup gblgw to port gbfxt truck\nport gbfxt to port sgsin vessel")
	if err != nil || synLegs[0].Mode != ModeRoad || synLegs[1].Mode != ModeSea || synLegs[0].From.Code != "GBLGW" {
		t.Fatalf("synonyms parse failed: %+v err=%v", synLegs, err)
	}

	res, err := CalculateMovementText(shanghaiMovementText, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Legs) != 3 || res.Units != "km" {
		t.Fatalf("unexpected movement result: legs=%d units=%s", len(res.Legs), res.Units)
	}
	pickup := res.Legs[0]
	if len(pickup.Feature.Geometry.Positions()) != 2 || pickup.Length() < 160 || pickup.Length() > 210 {
		t.Fatalf("unexpected pickup leg: len=%.1f", pickup.Length())
	}
	main := res.Legs[1]
	if main.To.Source != "unlocode" || main.To.Name != "Shanghai Pt" || main.Length() < 19000 || main.Length() > 20500 {
		t.Fatalf("unexpected sea leg: src=%s name=%s len=%.1f", main.To.Source, main.To.Name, main.Length())
	}

	// Consecutive legs join end to end
	melb, err := CalculateMovementText(melbourneMovementText, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(melb.Legs)-1; i++ {
		p1 := melb.Legs[i].Feature.Geometry.Positions()
		p2 := melb.Legs[i+1].Feature.Geometry.Positions()
		end := p1[len(p1)-1]
		start := p2[0]
		almostEqual(t, start[0], end[0], 1e-9, "join lon")
		almostEqual(t, start[1], end[1], 1e-9, "join lat")
	}

	rawJSON, err := melb.ToJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["type"] != "FeatureCollection" || int(doc["properties"].(map[string]any)["legs"].(float64)) != 4 {
		t.Fatalf("unexpected FeatureCollection JSON: %s", rawJSON[:200])
	}
}

func TestMovementTextExactParity(t *testing.T) {
	plan := PlanFrom(PlaceWaypoint("GBLGW")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("SGSIN"), ModeSea).
		ThenTo(PortWaypoint("AUMEL"), ModeSea).
		DeliverTo(PlaceWaypoint("AUMRS"), ModeRoad)
	opts := NewOptions()
	opts.ReturnPassages = true
	tonnes := 12.0
	teu := 2.0
	res, err := CalculateMovementPlan(plan, nil, opts, nil, &tonnes, &teu)
	if err != nil {
		t.Fatal(err)
	}

	wantTable := strings.Join([]string{
		"Leg Kind      Mode  From   To      Distance       Distance basis   Modelled transit time       CO2e rate  CO2e per tonne  CO2e total               Basis  Choke points",
		"                                                                                   hours      g per t-km  kg per t cargo          kg",
		"1   Pickup    Road  GBLGW  GBFXT        183 km   circuity_estimate                     3.0           125.0            22.9         457  teu_average_weight  ",
		"2   Main      Sea   GBFXT  SGSIN     15,402 km    maritime_network                   895.2             7.3           113.0       2,261                 teu  Gibraltar, Suez, Bab-el-Mandeb, Malacca",
		"3   Main      Sea   SGSIN  AUMEL      7,300 km    maritime_network                   391.6             7.3            53.6       1,072                 teu  Sunda",
		"4   Delivery  Road  AUMEL  AUMRS      1,011 km   circuity_estimate                    16.8           125.0           126.4       2,527  teu_average_weight  ",
		"Total                                23,896 km                                     1,306.7                           315.9       6,317                      for 12 t of cargo in 2 TEU",
		"Modelled minimum = 786.0 h travel + 376.7 h sea operations + 96 h port handling + 48 h connections = 1,306.7 h (54.4 days)",
	}, "\n")
	wantNotes := strings.Join([]string{
		"Distance basis = maritime_network/road_network are network routes; circuity_estimate is a planning estimate; great_circle is straight-line",
		"Timing         = planning lower bound from configured assumptions; excludes carrier schedules, customs and disruption",
		"CO2e rate      = grams of CO2e emitted moving 1 tonne 1 km (configured factor for the mode)",
		"CO2e per tonne = rate × leg distance: kg of CO2e for each tonne of cargo carried over the leg",
		"CO2e total     = kg of CO2e for this shipment: 73.4 g per TEU-km on sea legs, the greater of cargo weight and 10 t per TEU on road and rail legs, cargo weight on air legs",
	}, "\n")

	if got := res.ToText(false); got != wantTable {
		t.Fatalf("ToText(false) mismatch:\nGOT:\n%s\n\nWANT:\n%s", got, wantTable)
	}
	if got := res.ToText(true); got != wantTable+"\n"+wantNotes {
		t.Fatalf("ToText(true) mismatch:\nGOT:\n%s\n\nWANT:\n%s", got, wantTable+"\n"+wantNotes)
	}
}

func TestMultiStopAndConsolidationMovement(t *testing.T) {
	plan := PlanFromPickups(
		CollectFrom(PlaceWaypoint("GBMNC"), Kg(450), nil).To(PortWaypoint("GBFXT"), ModeRoad),
		CollectFrom(PlaceWaypoint("GBBHM"), Kg(1200), nil).
			ThenCollectFrom(PlaceWaypoint("GBCVT"), ModeRoad, Kg(830), nil).
			To(PortWaypoint("GBFXT"), ModeRoad),
	).ThenTo(PortWaypoint("CNSHA"), ModeSea).DeliverToEach(
		DropAt(PlaceWaypoint("CNSZX"), ModeRoad, nil, nil),
		DropAt(PlaceWaypoint("CNHGH"), ModeRoad, nil, nil).
			ThenDropAt(PlaceWaypoint("CNNGB"), ModeRoad, nil, nil),
	)
	if plan.Err() != nil {
		t.Fatal(plan.Err())
	}
	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	almostEqual(t, *res.Legs[0].CargoKg, 450, 1e-6, "pickup1")
	almostEqual(t, *res.Legs[1].CargoKg, 1200, 1e-6, "pickup2 leg1")
	almostEqual(t, *res.Legs[2].CargoKg, 2030, 1e-6, "pickup2 leg2")
	almostEqual(t, *res.Legs[3].CargoKg, 2480, 1e-6, "main")

	share := 2480.0 / 3.0
	almostEqual(t, *res.Legs[4].CargoKg, share, 1e-6, "deliv1")
	almostEqual(t, *res.Legs[5].CargoKg, 2*share, 1e-6, "deliv2 leg1")
	almostEqual(t, *res.Legs[6].CargoKg, share, 1e-6, "deliv2 leg2")
	if res.Legs[4].Co2eBasis() != "even_split" || res.Legs[3].Co2eBasis() != "tonnes" {
		t.Fatalf("unexpected CO2e basis: deliv=%s main=%s", res.Legs[4].Co2eBasis(), res.Legs[3].Co2eBasis())
	}

	// Single chain has no run/cargo_kg/even_split in JSON
	single := PlanFrom(PlaceWaypoint("GBMNC")).
		PickupTo(PortWaypoint("GBFXT"), ModeRoad).
		ThenTo(PortWaypoint("CNSHA"), ModeSea).
		DeliverTo(PlaceWaypoint("CNSZX"), ModeRoad)
	tonnes := 2.48
	singleRes, err := CalculateMovementPlan(single, nil, nil, nil, &tonnes, nil)
	if err != nil {
		t.Fatal(err)
	}
	sj, _ := singleRes.ToJSON(false)
	if strings.Contains(sj, `"run"`) || strings.Contains(sj, `"cargo_kg"`) || strings.Contains(sj, "even_split") {
		t.Fatalf("single chain JSON leaked run/cargo_kg/even_split")
	}

	// Invalid AirService rejected
	badAir := NewMovementRequest(&MovementLeg{
		From:       LocationFromCoordinate(Coordinate{0, 0}, "A"),
		To:         LocationFromCoordinate(Coordinate{1, 1}, "B"),
		Mode:       ModeAir,
		AirService: AirCargoService(99),
	})
	if _, err := CalculateMovement(badAir); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected invalid AirService error, got %v", err)
	}
}

func TestLocationWarningsAndPlaceholders(t *testing.T) {
	alps := Coordinate{10.0, 46.5}
	placeholder := Coordinate{0.0, 0.0}

	farLoc, _ := LocationFromCodeAndCoord("CNSZX", alps, "")
	cnshg, _ := LocationFromCode("CNSHG")
	req := NewMovementRequest(&MovementLeg{From: farLoc, To: cnshg, Mode: ModeRoad, Kind: LegPickup})
	req.RoadRoutingMode = RoadRoutingEstimateOnly
	res, err := CalculateMovement(req)
	if err != nil {
		t.Fatal(err)
	}
	lw := res.Legs[0].Feature.Properties.LocationWarning
	if lw == nil || !strings.HasPrefix(*lw, "Coordinates given for CNSZX lie ") || !strings.Contains(*lw, "beyond the 50 km tolerance") {
		t.Fatalf("unexpected mismatch warning: %v", lw)
	}

	phLoc, _ := LocationFromCodeAndCoord("CNSZX", placeholder, "Customer site")
	reqPH := NewMovementRequest(&MovementLeg{From: phLoc, To: cnshg, Mode: ModeRoad, Kind: LegPickup})
	resPH, err := CalculateMovement(reqPH)
	if err != nil {
		t.Fatal(err)
	}
	if resPH.Legs[0].From.Name != "Customer site" || resPH.Legs[0].Length() >= 2000 {
		t.Fatalf("placeholder should resolve to Shenzhen, got %+v len=%.1f", resPH.Legs[0].From, resPH.Legs[0].Length())
	}
	if !strings.Contains(*resPH.Legs[0].Feature.Properties.LocationWarning, "placeholder and were ignored") {
		t.Fatalf("unexpected placeholder warning: %v", *resPH.Legs[0].Feature.Properties.LocationWarning)
	}
}

func TestEmissionsAndAllowances(t *testing.T) {
	f33 := GlecDefaults()
	almostEqual(t, f33.SeaGramsPerTonneKm, f33.SeaGramsPerTeuKm/f33.AverageTonnesPerTeu, 1e-9, "v3.3 sea consistency")
	f32 := GlecV32Defaults()
	if f32.SeaGramsPerTeuKm != 71.7 || f32.RoadGramsPerTonneKm != f33.RoadGramsPerTonneKm {
		t.Fatalf("v3.2 mismatch")
	}

	// Sea service allowance corridors
	shg := Coordinate{122.07, 30.63}
	rtm := Coordinate{4.14, 51.95}
	jebel := Coordinate{55.03, 25.01}
	nyc := Coordinate{-74.05, 40.67}
	lax := Coordinate{-118.27, 33.73}

	if c, fr := ResolveSeaServiceAllowance([]string{PassageMalacca, PassageBabalmandab, PassageSuez, PassageGibraltar}, shg, rtm); c != "asia-north-europe" || fr != 0.63 {
		t.Fatalf("got %s %.2f", c, fr)
	}
	if c, fr := ResolveSeaServiceAllowance([]string{PassageOrmuz, PassageBabalmandab, PassageSuez, PassageGibraltar}, jebel, rtm); c != "gulf-europe" || fr != 1.57 {
		t.Fatalf("got %s %.2f", c, fr)
	}
	if c, fr := ResolveSeaServiceAllowance([]string{PassagePanama}, shg, nyc); c != "panama" || fr != 0.24 {
		t.Fatalf("got %s %.2f", c, fr)
	}
	if c, fr := ResolveSeaServiceAllowance(nil, shg, lax); c != "transpacific" || fr != 0.12 {
		t.Fatalf("got %s %.2f", c, fr)
	}
	if c, fr := ResolveSeaServiceAllowance(nil, rtm, nyc); c != "transatlantic" || fr != 0.80 {
		t.Fatalf("got %s %.2f", c, fr)
	}

	// Rail service allowance
	segs := []RailSegment{
		{Owner: "BNSF", Km: 1400},
		{Owner: "UP", Km: 600},
		{Owner: "BNSF", Km: 900},
		{Owner: "NIRC", Km: 70},
		{Owner: "NS", Km: 1200},
	}
	if got := CountClassIInterchanges(segs); got != 1 {
		t.Fatalf("CountClassIInterchanges = %d, want 1", got)
	}
	if CountBorderCrossings("CA", "US") != 1 || CountBorderCrossings("CA", "MX") != 2 || CountBorderCrossings("US", "US") != 0 {
		t.Fatalf("border crossing count mismatch")
	}
}
