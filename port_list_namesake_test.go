package traderouter

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"testing"
)

func b3LoadRawPortCodes(t *testing.T) []string {
	t.Helper()
	data, err := readEmbeddedGzip("ports.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(ports.json.gz) failed: %v", err)
	}
	var raw []struct {
		Port string `json:"port"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("json.Unmarshal(ports.json.gz) failed: %v", err)
	}
	codes := make([]string, len(raw))
	for i, r := range raw {
		codes[i] = r.Port
	}
	return codes
}

func b3MustDistanceKm(t *testing.T, a, b Coordinate) float64 {
	t.Helper()
	d, err := DistanceKm(a, b)
	if err != nil {
		t.Fatalf("DistanceKm(%v, %v) failed: %v", a, b, err)
	}
	return d
}

func TestPortListNamesake_Locate_PrefersUnLocodeOverAFarAwayNamesakeInThePortList(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"USPIT", -80.00, 40.44},  // The port list's USPIT is Pilottown, Louisiana.
		{"USPHX", -112.07, 33.45}, // Phoenix, Louisiana, on the Mississippi.
		{"USBNA", -86.78, 36.17},  // Nashville, Michigan.
		{"USCMH", -83.00, 39.96},  // Columbus, Georgia.
		{"MXMTY", -100.32, 25.68}, // A Monterrey in Chiapas.
		{"CRSJO", -84.08, 9.93},   // San Jose with its longitude sign flipped.
		{"PHOLO", 120.28, 14.83},  // Olongapo, placed 116 km south in Batangas.
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "unlocode" {
				t.Fatalf("expected Source 'unlocode', got %q", resolved.Source)
			}
			if resolved.Port != nil {
				t.Fatalf("expected nil Port, got %v", resolved.Port)
			}
			dist := b3MustDistanceKm(t, resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if dist >= 25.0 {
				t.Fatalf("expected distance < 25.0 km, got %v km", dist)
			}
		})
	}
}

// UN/LOCODE files these as airports, under the IATA code the port list uses for the city or its port.
func TestPortListNamesake_Locate_PrefersUnLocodeWhenItRecordsANamedAirport(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"CNNGB", 121.462, 29.827}, // Ningbo Lishe; the port list's CNNGB is the port of Ningbo, 11 km away.
		{"CNSHA", 121.336, 31.198}, // Shanghai Hongqiao, 27 km from the port list's Shanghai.
		{"CNTAO", 120.088, 36.362}, // Qingdao Jiaodong, 42 km from the port list's Qingdao.
		{"USJFK", -73.779, 40.640}, // John F. Kennedy, 39 km from the port list's position.
		{"BHBAH", 50.638, 26.267},  // Bahrain International Airport.
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "unlocode" {
				t.Fatalf("expected Source 'unlocode', got %q", resolved.Source)
			}
			if resolved.Port != nil {
				t.Fatalf("expected nil Port, got %v", resolved.Port)
			}
			dist := b3MustDistanceKm(t, resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if dist >= 2.0 {
				t.Fatalf("expected distance < 2.0 km, got %v km", dist)
			}
		})
	}
}

func TestPortListNamesake_Locate_KeepsThePortListForAnAirportWithACityName(t *testing.T) {
	// UN/LOCODE files USATL as Atlanta, an airport without "Apt" in its name, so the port list's Atlanta stands.
	resolved, err := Locate("USATL")
	if err != nil {
		t.Fatalf("Locate(USATL) failed: %v", err)
	}
	if resolved.Source != "ports" {
		t.Fatalf("expected Source 'ports', got %q", resolved.Source)
	}
}

func TestPortListNamesake_Movement_AirLegFromNingboAirportStartsAtTheAirport(t *testing.T) {
	res, err := CalculateMovementText("CNNGB to GBLHR Air", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	dist := b3MustDistanceKm(t, res.Legs[0].From.Coordinate, Coordinate{Longitude: 121.462, Latitude: 29.827})
	if dist >= 1.0 {
		t.Fatalf("expected distance < 1.0 km, got %v km", dist)
	}
}

func TestPortListNamesake_Movement_SeaLegFromAnAirportCodeDeclaredASeaPortStartsAtThePortListPort(t *testing.T) {
	legs, err := ParseMovement("CNNGB to NLRTM Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.AdditionalLocationFunctions["CNNGB"] = FuncSeaPort

	res, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.From.Source != "ports" {
		t.Fatalf("the caller declared CNNGB a sea port, so it means the port of Ningbo: expected Source 'ports', got %q", leg.From.Source)
	}
	if leg.Feature.Properties.PortOrigin == nil || leg.Feature.Properties.PortOrigin.Name != "Ningbo" {
		t.Fatalf("expected PortOrigin.Name 'Ningbo', got %v", leg.Feature.Properties.PortOrigin)
	}
}

// UN/LOCODE files each as the city's airport; the port list holds the city's port under the same code.
func TestPortListNamesake_Movement_SeaLegAtANamedAirportCodeUsesThePortListPort(t *testing.T) {
	cases := []struct {
		code     string
		portName string
	}{
		{"CNSHA", "Shanghai"},
		{"CNNGB", "Ningbo"},
		{"CNXMN", "Xiamen"},
		{"CNTAO", "Qingdao"},
		{"CNDLC", "Dalian"},
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			res, err := CalculateMovementText(tc.code+" to NLRTM Sea", nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}
			if len(res.Legs) != 1 {
				t.Fatalf("expected 1 leg, got %d", len(res.Legs))
			}
			leg := res.Legs[0]
			if leg.From.Source != "ports" {
				t.Fatalf("expected Source 'ports', got %q", leg.From.Source)
			}
			if leg.From.Port == nil || leg.From.Port.Name != tc.portName {
				t.Fatalf("expected From.Port.Name %q, got %v", tc.portName, leg.From.Port)
			}
			if !leg.From.HasFunctions || leg.From.Functions&FuncSeaPort == 0 {
				t.Fatalf("expected From.Functions to have FuncSeaPort, got HasFunctions=%v Functions=%v", leg.From.HasFunctions, leg.From.Functions)
			}
			if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "maritime_network" {
				t.Fatalf("expected DistanceBasis 'maritime_network', got %v", leg.Feature.Properties.DistanceBasis)
			}
		})
	}
}

// The port list files these inland cities under the airport's code, far from the maritime network.
func TestPortListNamesake_Movement_SeaLegAtANamedAirportCodeInlandIsStillRejected(t *testing.T) {
	cases := []string{
		"CNCGO", // Zhengzhou.
		"CNTYN", // Taiyuan.
		"USTUS", // Tucson.
		"USMSP", // Minneapolis, flagged a terminal in the port list.
	}

	for _, code := range cases {
		t.Run(code, func(t *testing.T) {
			_, err := CalculateMovementText(code+" to NLRTM Sea", nil, nil, nil, nil, nil)
			if err == nil {
				t.Fatalf("expected ErrInvalidArgument for %s, got nil", code)
			}
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
			pattern := regexp.MustCompile(`Sea.*` + regexp.QuoteMeta(code) + `.*airport`)
			if !pattern.MatchString(err.Error()) {
				t.Fatalf("expected error matching %q, got %q", pattern.String(), err.Error())
			}
		})
	}
}

func TestPortListNamesake_Movement_DeclaredSeaPortStillUsesAnInlandPortListRecord(t *testing.T) {
	// A declaration is the caller's own statement, so it is not second-guessed by the network check.
	legs, err := ParseMovement("CNCGO to NLRTM Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	request := NewMovementRequest(legs...)
	request.AdditionalLocationFunctions["CNCGO"] = FuncSeaPort

	res, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 1 || res.Legs[0].From.Source != "ports" {
		t.Fatalf("expected 1 leg with From.Source 'ports', got %+v", res.Legs)
	}
}

func TestPortListNamesake_Movement_RoadLegJoiningASeaLegAtANamedAirportCodeEndsAtThePort(t *testing.T) {
	cnszx, err := LocationFromCode("CNSZX")
	if err != nil {
		t.Fatal(err)
	}
	cnsha, err := LocationFromCode("CNSHA")
	if err != nil {
		t.Fatal(err)
	}
	nlrtm, err := LocationFromCode("NLRTM")
	if err != nil {
		t.Fatal(err)
	}

	request := NewMovementRequest(
		&MovementLeg{From: cnszx, To: cnsha, Mode: ModeRoad, Kind: LegPickup},
		&MovementLeg{From: cnsha, To: nlrtm, Mode: ModeSea, Kind: LegMain},
	)
	request.RoadRoutingMode = RoadRoutingEstimateOnly

	res, err := DefaultEngine().CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 2 {
		t.Fatalf("expected 2 legs, got %d", len(res.Legs))
	}
	if res.Legs[0].To.Source != "ports" {
		t.Fatalf("expected legs[0].To.Source 'ports', got %q", res.Legs[0].To.Source)
	}
	if res.Legs[1].From.Coordinate != res.Legs[0].To.Coordinate {
		t.Fatalf("expected legs[1].From.Coordinate (%v) == legs[0].To.Coordinate (%v)", res.Legs[1].From.Coordinate, res.Legs[0].To.Coordinate)
	}
}

func TestPortListNamesake_Movement_NamedAirportCodeOnAnAirLegStaysAtTheAirportEvenWithASeaLeg(t *testing.T) {
	// Every leg touching a code shares one position, so a code used for both air and sea keeps the airport.
	krpus, err := LocationFromCode("KRPUS")
	if err != nil {
		t.Fatal(err)
	}
	cnsha, err := LocationFromCode("CNSHA")
	if err != nil {
		t.Fatal(err)
	}
	gblhr, err := LocationFromCode("GBLHR")
	if err != nil {
		t.Fatal(err)
	}

	request := NewMovementRequest(
		&MovementLeg{From: krpus, To: cnsha, Mode: ModeSea, Kind: LegMain},
		&MovementLeg{From: cnsha, To: gblhr, Mode: ModeAir, Kind: LegMain},
	)

	_, err = DefaultEngine().CalculateMovement(request)
	if err == nil {
		t.Fatal("expected ErrInvalidArgument, got nil")
	}
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	pattern := regexp.MustCompile(`Sea.*CNSHA.*airport.*AdditionalLocationFunctions`)
	if !pattern.MatchString(err.Error()) {
		t.Fatalf("expected error matching %q, got %q", pattern.String(), err.Error())
	}
}

func TestPortListNamesake_Locate_StillPrefersTheAirportForANamedAirportCode(t *testing.T) {
	// Locate has no leg to read the mode from, so it keeps UN/LOCODE's airport.
	resolved, err := Locate("CNSHA")
	if err != nil {
		t.Fatalf("Locate(CNSHA) failed: %v", err)
	}
	if resolved.Source != "unlocode" {
		t.Fatalf("expected Source 'unlocode', got %q", resolved.Source)
	}
}

func TestPortListNamesake_CalculateRoute_StillRoutesAnAirportCodeFromThePortList(t *testing.T) {
	// The port-code route API reads the port list alone, so CNNGB stays the port of Ningbo there.
	route, err := CalculateByCode("CNNGB", "NLRTM", nil)
	if err != nil {
		t.Fatalf("CalculateByCode(CNNGB, NLRTM) failed: %v", err)
	}
	if route.Properties.PortOrigin == nil || route.Properties.PortOrigin.Name != "Ningbo" {
		t.Fatalf("expected PortOrigin.Name 'Ningbo', got %v", route.Properties.PortOrigin)
	}
}

func TestPortListNamesake_Locate_KeepsThePortListWithin50KmAndDropsItBeyond(t *testing.T) {
	// Cabo Negro's harbour is 49 km from UN/LOCODE's position; Winnipeg's port-list entry is 50.2 km from the city.
	caboNegro, err := Locate("CLCNX")
	if err != nil {
		t.Fatalf("Locate(CLCNX) failed: %v", err)
	}
	if caboNegro.Source != "ports" {
		t.Fatalf("expected CLCNX Source 'ports', got %q", caboNegro.Source)
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes() failed: %v", err)
	}
	clcnx := unLocodes.GetByCode("CLCNX")
	if clcnx == nil || clcnx.Coordinate == nil {
		t.Fatal("expected CLCNX UN/LOCODE record with coordinate")
	}
	dist := b3MustDistanceKm(t, caboNegro.Coordinate, *clcnx.Coordinate)
	if dist < 45.0 || dist > 50.0 {
		t.Fatalf("expected CLCNX distance in [45.0, 50.0], got %v", dist)
	}

	winnipeg, err := Locate("CAWNP")
	if err != nil {
		t.Fatalf("Locate(CAWNP) failed: %v", err)
	}
	if winnipeg.Source != "unlocode" {
		t.Fatalf("expected CAWNP Source 'unlocode', got %q", winnipeg.Source)
	}
}

func TestPortListNamesake_Locate_StillUsesThePortListWhenUnLocodeHasNoPosition(t *testing.T) {
	cases := []string{
		"AEJEA", // In UN/LOCODE without a coordinate.
		"ALVLO", // Not in UN/LOCODE at all.
	}

	for _, code := range cases {
		t.Run(code, func(t *testing.T) {
			resolved, err := Locate(code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", code, err)
			}
			if resolved.Source != "ports" {
				t.Fatalf("expected Source 'ports', got %q", resolved.Source)
			}
			if resolved.Port == nil {
				t.Fatal("expected non-nil Port")
			}
		})
	}
}

func TestPortListNamesake_Locate_RejectsAPortListNamesakeWhenUnLocodeHasNoPosition(t *testing.T) {
	cases := []struct {
		code         string
		unLocodeName string
		portListName string
	}{
		{"USAAB", "Anamosa", "Bell Bay"},
		{"USLIL", "Lakeville", "Lilesville"},
		{"CASKE", "Saint-Anne-de-Kent", "Sherbrooke"},
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			_, err := Locate(tc.code)
			if err == nil {
				t.Fatalf("expected ErrInvalidArgument for %s, got nil", tc.code)
			}
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument, got %v", err)
			}
			pattern := regexp.MustCompile(
				`^UN/LOCODE knows '` + regexp.QuoteMeta(tc.code) + `' as ` + regexp.QuoteMeta(tc.unLocodeName) +
					` .*no coordinates.* The port list's ` + regexp.QuoteMeta(tc.code) + `, ` + regexp.QuoteMeta(tc.portListName) + `, is a different place\.`,
			)
			if !pattern.MatchString(err.Error()) {
				t.Fatalf("expected error matching %q, got %q", pattern.String(), err.Error())
			}
		})
	}
}

func TestPortListNamesake_Locate_StillUsesThePortListForASpellingVariant(t *testing.T) {
	cases := []string{
		"FIHEL", // Helsinki, filed by UN/LOCODE as Helsingfors (Helsinki).
		"RUPRN", // Poronaysk and Poronaisk.
		"RUNIA", // Nikolaevsk on Amur and Nikolayevsk-na-Amure.
		"JPSGM", // Shiogama and Sendaishiogama.
		"SNMBA", // M'Bao Oil Terminal and M'bao Terminal.
	}

	for _, code := range cases {
		t.Run(code, func(t *testing.T) {
			resolved, err := Locate(code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", code, err)
			}
			if resolved.Source != "ports" {
				t.Fatalf("expected Source 'ports', got %q", resolved.Source)
			}
		})
	}
}

func TestPortListNamesake_Locate_ResolvesEveryPortListCodeWithDuplicateRecords(t *testing.T) {
	// INNSA is listed as both Jawaharlal Nehru Port and Nhava Sheva, and UN/LOCODE has no position to choose by.
	engine := DefaultEngine()
	rawCodes := b3LoadRawPortCodes(t)
	counts := make(map[string]int, len(rawCodes))
	for _, code := range rawCodes {
		counts[code]++
	}
	var duplicated []string
	for code, count := range counts {
		if count > 1 {
			duplicated = append(duplicated, code)
		}
	}

	if !slices.Contains(duplicated, "INNSA") {
		t.Fatalf("expected duplicated port codes to contain INNSA, got %v", duplicated)
	}
	for _, code := range duplicated {
		if _, err := engine.Locate(code); err != nil {
			t.Fatalf("%s has duplicate port-list records: Locate failed: %v", code, err)
		}
	}
}

func TestPortListNamesake_Movement_SeaLegFromNhavaShevaRoutes(t *testing.T) {
	plan := PlanFrom(PortWaypoint("INNSA")).
		ThenTo(PortWaypoint("AEJEA"), ModeSea)

	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.From.Port == nil || !leg.From.Port.IsTerminal() {
		t.Fatalf("expected From.Port.IsTerminal() == true, got %v", leg.From.Port)
	}
	dist := b3MustDistanceKm(t, leg.From.Coordinate, Coordinate{Longitude: 72.95, Latitude: 18.95})
	if dist >= 10.0 {
		t.Fatalf("expected distance < 10.0 km, got %v km", dist)
	}
	if leg.Length() < 1800.0 || leg.Length() > 2600.0 {
		t.Fatalf("expected leg.Length() in [1800.0, 2600.0], got %v", leg.Length())
	}
}

func TestPortListNamesake_CalculateRoute_AcceptsAPortCodeWithDuplicateRecords(t *testing.T) {
	cases := []struct {
		origin      string
		destination string
	}{
		{"INNSA", "AEJEA"}, // No UN/LOCODE position: the records are 4 km apart, so either is the port.
		{"CAVAN", "CNSHA"}, // UN/LOCODE has a position, so the nearest record is taken.
	}

	for _, tc := range cases {
		t.Run(tc.origin+"_"+tc.destination, func(t *testing.T) {
			route, err := DefaultEngine().CalculateRouteByCode(tc.origin, tc.destination, nil)
			if err != nil {
				t.Fatalf("CalculateRouteByCode(%s, %s) failed: %v", tc.origin, tc.destination, err)
			}
			if route.Properties.PortOrigin == nil || route.Properties.PortOrigin.PortCode != tc.origin {
				t.Fatalf("expected PortOrigin.PortCode %q, got %v", tc.origin, route.Properties.PortOrigin)
			}
			if route.Properties.Length <= 0.0 {
				t.Fatalf("expected Length > 0.0, got %v", route.Properties.Length)
			}
		})
	}
}

func TestPortListNamesake_Locate_NeverTakesAPortListPositionMoreThan50KmFromUnLocode(t *testing.T) {
	// Guards the rule across every port-list code, including any added by a later data update.
	engine := DefaultEngine()
	rawCodes := b3LoadRawPortCodes(t)
	seen := make(map[string]struct{}, len(rawCodes))
	codes := make([]string, 0, len(rawCodes))
	for _, code := range rawCodes {
		if _, ok := seen[code]; !ok {
			seen[code] = struct{}{}
			codes = append(codes, code)
		}
	}

	if len(codes) <= 3000 {
		t.Fatalf("expected > 3000 distinct port codes, got %d", len(codes))
	}
	unLocodes, err := engine.UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes() failed: %v", err)
	}
	for _, code := range codes {
		u := unLocodes.GetByCode(code)
		if u == nil || u.Coordinate == nil {
			continue
		}
		resolved, err := engine.Locate(code)
		if err != nil {
			t.Fatalf("Locate(%s) failed: %v", code, err)
		}
		if resolved.Source == "ports" {
			dist := b3MustDistanceKm(t, resolved.Coordinate, *u.Coordinate)
			if dist > 50.0 {
				t.Fatalf("%s must not resolve to a namesake: distance %v km > 50.0 km", code, dist)
			}
		}
	}
}

func TestPortListNamesake_Corrections_PlaceCodesWhereTheirOwnRecordsPutThem(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"ASPPG", -170.67, -14.28}, // UNECE puts Pago Pago in the northern hemisphere.
		{"CDBNW", 12.38, -5.98},    // And Banana, Congo.
		{"ESSCI", -7.43, 43.70},    // GeoNames linked San Ciprian to Aldan, 194 km south.
		{"USHPZ", -80.01, 35.96},   // UNECE puts High Point, North Carolina, in West Virginia.
		{"GRRAF", 24.01, 38.02},    // GeoNames linked a hamlet of Rafina in Thessaly, not the Attica ferry port.
		{"VELEC", -71.52, 10.70},   // GeoNames linked a La Estacada in Apure, not the one on Lake Maracaibo.
	}

	sourcePattern := regexp.MustCompile(`^(World Port Index \d+ .+, linked by UN/LOCODE|GeoNames, .+, geonameId \d+.*); replaces `)
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			record := unLocodes.GetByCode(tc.code)
			if record == nil || record.Coordinate == nil {
				t.Fatalf("expected UN/LOCODE record with coordinate for %s", tc.code)
			}
			dist := b3MustDistanceKm(t, *record.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if dist >= 2.0 {
				t.Fatalf("expected distance < 2.0 km, got %v km", dist)
			}
			if !sourcePattern.MatchString(record.CoordinateSource) {
				t.Fatalf("CoordinateSource %q did not match expected pattern", record.CoordinateSource)
			}
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "ports" {
				t.Fatalf("the corrected position agrees with the port list: expected Source 'ports', got %q", resolved.Source)
			}
		})
	}
}

func TestPortListNamesake_Movement_SeaLegFromRafinaLeavesFromAttica(t *testing.T) {
	plan := PlanFrom(PortWaypoint("GRRAF")).
		ThenTo(PortWaypoint("GRPIR"), ModeSea)

	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	if res.Legs[0].Length() >= 200.0 {
		t.Fatalf("Rafina and Piraeus are both on the Attica coast: expected Length < 200.0, got %v", res.Legs[0].Length())
	}
}

func TestPortListNamesake_Movement_SeaLegFromOlongapoLeavesFromSubicBay(t *testing.T) {
	plan := PlanFrom(PortWaypoint("PHOLO")).
		ThenTo(PortWaypoint("PHMNL"), ModeSea)

	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.From.Source != "unlocode" {
		t.Fatalf("expected From.Source 'unlocode', got %q", leg.From.Source)
	}
	if leg.Length() < 80.0 || leg.Length() > 200.0 {
		t.Fatalf("expected leg.Length() in [80.0, 200.0], got %v", leg.Length())
	}
}

func TestPortListNamesake_Movement_ChicagoToPhoenixRoutesToArizona(t *testing.T) {
	plan := PlanFrom(PlaceWaypoint("USCHI")).ThenTo(PlaceWaypoint("USPHX"), ModeRail)
	if plan.Err() != nil {
		t.Fatalf("plan error: %v", plan.Err())
	}
	request := NewMovementRequest(plan.Legs()...)
	request.AdditionalLocationFunctions["USPHX"] = FuncRailTerminal

	res, err := CalculateMovement(request)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "rail_network" {
		t.Fatalf("expected DistanceBasis 'rail_network', got %v", leg.Feature.Properties.DistanceBasis)
	}
	if leg.Length() < 2700.0 || leg.Length() > 3200.0 {
		t.Fatalf("expected leg.Length() in [2700.0, 3200.0], got %v", leg.Length())
	}
}

func TestPortListNamesake_Movement_MonterreyToLaredoRoutesOnTheRailNetwork(t *testing.T) {
	plan := PlanFrom(StationWaypoint("MXMTY")).
		ThenTo(StationWaypoint("USLRD"), ModeRail)

	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("expected 1 leg, got %d", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "rail_network" {
		t.Fatalf("expected DistanceBasis 'rail_network', got %v", leg.Feature.Properties.DistanceBasis)
	}
	if leg.Feature.Properties.Railroads == nil || !slices.Contains(*leg.Feature.Properties.Railroads, "CPKC") {
		t.Fatalf("expected Railroads to contain CPKC, got %v", leg.Feature.Properties.Railroads)
	}
	if leg.Length() < 250.0 || leg.Length() > 400.0 {
		t.Fatalf("expected leg.Length() in [250.0, 400.0], got %v", leg.Length())
	}
}
