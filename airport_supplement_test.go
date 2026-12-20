package traderouter

import (
	"encoding/json"
	"strings"
	"testing"
)

func b4AirportSupLoadEntries(t *testing.T) []functionSupplementEntry {
	t.Helper()
	data, err := readEmbeddedBytes("unlocode-airport-supplement.json")
	if err != nil {
		t.Fatalf("Airport supplement is not embedded: %v", err)
	}
	var entries []functionSupplementEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("failed to parse unlocode-airport-supplement.json: %v", err)
	}
	return entries
}

func b4AirportSupLoadRailCodes(t *testing.T) map[string]struct{} {
	t.Helper()
	data, err := readEmbeddedBytes("unlocode-rail-supplement.json")
	if err != nil {
		t.Fatalf("Rail supplement is not embedded: %v", err)
	}
	var entries []functionSupplementEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("failed to parse unlocode-rail-supplement.json: %v", err)
	}
	out := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		out[entry.Code] = struct{}{}
	}
	return out
}

func TestAirportSupplement_Entries_AreUniqueSourcedAndNameTheirCode(t *testing.T) {
	entries := b4AirportSupLoadEntries(t)
	if len(entries) == 0 {
		t.Fatalf("airport supplement entries must not be empty")
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, dup := seen[entry.Code]; dup {
			t.Fatalf("duplicate airport supplement code %q", entry.Code)
		}
		seen[entry.Code] = struct{}{}

		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s must be a UN/LOCODE", entry.Code)
		}
		if record.Name != entry.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", entry.Code, entry.Name, record.Name)
		}
		if !strings.Contains(entry.Source, "https://") {
			t.Fatalf("%s must cite a source containing https://, got %q", entry.Code, entry.Source)
		}
	}
}

func TestAirportSupplement_Entries_AddOnlyTheAirportFunctionWherePublishedRowsLackIt(t *testing.T) {
	published, err := loadRawUnLocodeFunctions()
	if err != nil {
		t.Fatalf("loadRawUnLocodeFunctions failed: %v", err)
	}
	railTerminals := b4AirportSupLoadRailCodes(t)
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, entry := range b4AirportSupLoadEntries(t) {
		original, ok := published[strings.ToUpper(entry.Code)]
		if !ok {
			t.Fatalf("%s not found in published unlocode.json.gz", entry.Code)
		}
		if original&FuncAirport != FuncNone {
			t.Fatalf("%s is supplemented only because its row records no airport, got functions %v", entry.Code, original)
		}
		rail := FuncNone
		if _, ok := railTerminals[entry.Code]; ok {
			rail = FuncRailTerminal
		}
		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s missing from UnLocodes", entry.Code)
		}
		want := original | FuncAirport | rail
		if record.Functions != want {
			t.Fatalf("%s must keep its published functions: got %v, want %v", entry.Code, record.Functions, want)
		}
	}
}

func TestAirportSupplement_Ningbo_TakesTheFunctionsUnece20251Lists(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}
	ningbo := unLocodes.GetByCode("CNNBO")
	if ningbo == nil {
		t.Fatalf("CNNBO not found")
	}

	want := FuncSeaPort | FuncRailTerminal | FuncAirport
	if ningbo.Functions != want {
		t.Fatalf("CNNBO Functions = %v, want %v", ningbo.Functions, want)
	}
	if ningbo.Coordinate == nil {
		t.Fatalf("CNNBO Coordinate must not be nil")
	}
}

func TestAirportSupplement_Movement_CityCodeWithASupplementedAirportCanEndAnAirLeg(t *testing.T) {
	cases := []struct {
		code   string
		source string
	}{
		{"FIHEL", "ports"}, // UNECE 2025-1 lists Helsinki as an airport; the port list keeps its position.
		{"TWKHH", "ports"}, // And Kaohsiung.
		{"ITMIL", "ports"}, // MIL is the IATA code for all Milan airports; the code stays in the city.
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			rec := unLocodes.GetByCode(tc.code)
			if rec == nil || !rec.IsAirport() {
				t.Fatalf("%s expected IsAirport()==true", tc.code)
			}

			res, err := CalculateMovementText(tc.code+" to DEFRA Air", nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}
			if len(res.Legs) != 1 {
				t.Fatalf("len(Legs) = %d, want 1", len(res.Legs))
			}
			leg := res.Legs[0]
			if leg.From.Source != tc.source {
				t.Fatalf("From.Source = %q, want %q", leg.From.Source, tc.source)
			}
			if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "great_circle" {
				t.Fatalf("DistanceBasis = %v, want great_circle", leg.Feature.Properties.DistanceBasis)
			}
			if !(leg.Length() > 400.0) {
				t.Fatalf("leg.Length() = %v, want > 400.0", leg.Length())
			}
		})
	}
}

func TestAirportSupplement_Movement_HelsinkiAndKaohsiungStillEndSeaLegsAtTheirPorts(t *testing.T) {
	res, err := CalculateMovementText("FIHEL to TWKHH Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "maritime_network" {
		t.Fatalf("DistanceBasis = %v, want maritime_network", leg.Feature.Properties.DistanceBasis)
	}
}

func TestAirportSupplement_Movement_NingboCanBeASeaPortStationAndAirport(t *testing.T) {
	plan := PlanFrom(StationWaypoint("CNXIA")).
		ThenTo(StationWaypoint("CNNBO"), ModeRail).
		ThenTo(PortWaypoint("NLRTM"), ModeSea)

	movement, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(movement.Legs) != 2 {
		t.Fatalf("len(Legs) = %d, want 2", len(movement.Legs))
	}
	if movement.Legs[0].Feature.Properties.DistanceBasis == nil || *movement.Legs[0].Feature.Properties.DistanceBasis != "great_circle" {
		t.Fatalf("Legs[0].DistanceBasis = %v, want great_circle", movement.Legs[0].Feature.Properties.DistanceBasis)
	}
	if movement.Legs[1].Feature.Properties.DistanceBasis == nil || *movement.Legs[1].Feature.Properties.DistanceBasis != "maritime_network" {
		t.Fatalf("Legs[1].DistanceBasis = %v, want maritime_network", movement.Legs[1].Feature.Properties.DistanceBasis)
	}

	airRes, err := CalculateMovementText("CNNBO to GBLHR Air", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText(CNNBO to GBLHR Air) failed: %v", err)
	}
	if len(airRes.Legs) != 1 {
		t.Fatalf("len(airRes.Legs) = %d, want 1", len(airRes.Legs))
	}
	air := airRes.Legs[0]
	if air.From.Code != "CNNBO" {
		t.Fatalf("air.From.Code = %q, want CNNBO", air.From.Code)
	}
	distKm, err := DistanceKm(air.From.Coordinate, Coordinate{Longitude: 121.55, Latitude: 29.86667})
	if err != nil {
		t.Fatalf("DistanceKm failed: %v", err)
	}
	if !(distKm < 0.1) {
		t.Fatalf("distance from UNECE Ningbo position = %v km, want < 0.1 km (Ningbo keeps its UNECE position)", distKm)
	}
	if air.Feature.Properties.DistanceBasis == nil || *air.Feature.Properties.DistanceBasis != "great_circle" {
		t.Fatalf("air DistanceBasis = %v, want great_circle", air.Feature.Properties.DistanceBasis)
	}
}
