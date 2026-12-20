package traderouter

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func b5LoadRailSupplementEntries(t *testing.T) []functionSupplementEntry {
	t.Helper()
	raw, err := readEmbeddedBytes("unlocode-rail-supplement.json")
	if err != nil {
		t.Fatalf("rail supplement is not embedded: %v", err)
	}
	var entries []functionSupplementEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("unmarshal unlocode-rail-supplement.json: %v", err)
	}
	return entries
}

func b5LoadAirportSupplementCodes(t *testing.T) map[string]struct{} {
	t.Helper()
	raw, err := readEmbeddedBytes("unlocode-airport-supplement.json")
	if err != nil {
		t.Fatalf("airport supplement is not embedded: %v", err)
	}
	var entries []functionSupplementEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("unmarshal unlocode-airport-supplement.json: %v", err)
	}
	out := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		out[entry.Code] = struct{}{}
	}
	return out
}

func TestRailSupplement_Entries_AreUniqueSourcedAndNameTheirCode(t *testing.T) {
	entries := b5LoadRailSupplementEntries(t)
	if len(entries) == 0 {
		t.Fatalf("rail supplement entries should not be empty")
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, dup := seen[entry.Code]; dup {
			t.Fatalf("duplicate rail supplement code: %s", entry.Code)
		}
		seen[entry.Code] = struct{}{}

		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s must be a UN/LOCODE", entry.Code)
		}
		if record.Name != entry.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", entry.Code, entry.Name, record.Name)
		}
		// Beaumont (USBPT) has no UN/LOCODE coordinate and resolves from the port list.
		if _, err := Locate(entry.Code); err != nil {
			t.Fatalf("%s must resolve to a position for rail legs: %v", entry.Code, err)
		}
		if !strings.Contains(entry.Source, "https://") {
			t.Fatalf("%s must cite a source (got %q)", entry.Code, entry.Source)
		}
	}
}

func TestRailSupplement_Entries_AddOnlyTheRailFunctionWhereUnecePublishesNone(t *testing.T) {
	published, err := loadRawUnLocodeFunctions()
	if err != nil {
		t.Fatalf("loadRawUnLocodeFunctions failed: %v", err)
	}
	airports := b5LoadAirportSupplementCodes(t)
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, entry := range b5LoadRailSupplementEntries(t) {
		original, ok := published[strings.ToUpper(entry.Code)]
		if !ok {
			t.Fatalf("%s not found in published UN/LOCODE dataset", entry.Code)
		}
		if original&(FuncRailTerminal|FuncMultimodal) != FuncNone {
			t.Fatalf("%s is supplemented only because UNECE records no rail function (published=%d)", entry.Code, original)
		}
		airport := FuncNone
		if _, isAirport := airports[entry.Code]; isAirport {
			airport = FuncAirport
		}
		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s not found in UnLocodes", entry.Code)
		}
		want := original | FuncRailTerminal | airport
		if record.Functions != want {
			t.Fatalf("%s must keep its published functions: got %d, want %d", entry.Code, record.Functions, want)
		}
	}
}

func TestRailSupplement_Movement_LosAngelesToChicagoByCodeRoutesOnTheRailNetwork(t *testing.T) {
	plan := PlanFrom(StationWaypoint("USLAX")).
		ThenTo(StationWaypoint("USCHI"), ModeRail)

	result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "rail_network", "DistanceBasis")
	b5AssertInRange(t, leg.Length(), 3300.0, 3800.0, "leg.Length()")
}

func TestRailSupplement_Movement_TangerMedThroughMontrealToDetroitByCodeRoutesOnTheRailNetwork(t *testing.T) {
	plan := PlanFrom(PortWaypoint("MAPTM")).
		ThenTo(PortWaypoint("CAMTR"), ModeSea).
		ThenTo(StationWaypoint("USDET"), ModeRail)

	result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(result.Legs) < 2 {
		t.Fatalf("len(Legs) = %d, want >= 2", len(result.Legs))
	}
	rail := result.Legs[1]

	b5AssertStrPtr(t, rail.Feature.Properties.DistanceBasis, "rail_network", "DistanceBasis")
	if rail.Feature.Properties.Railroads == nil || !slices.Contains(*rail.Feature.Properties.Railroads, "CN") {
		t.Fatalf("Railroads = %v, want containing CN", rail.Feature.Properties.Railroads)
	}
	b5AssertInRange(t, rail.Length(), 850.0, 1000.0, "rail.Length()")
}

func TestRailSupplement_Movement_SupplementedRampsRouteOnTheRailNetworkByCode(t *testing.T) {
	cases := []struct {
		origin      string
		destination string
	}{
		{"USJOT", "USLAX"}, // Chicago-area ramp to the Los Angeles ports.
		{"USCHS", "USATL"}, // Port of Charleston inland.
		{"USSLC", "USOAK"},
		{"USEZA", "USCHI"}, // Port Elizabeth on-dock rail to Chicago.
		{"USMIA", "USJAX"}, // FEC from PortMiami.
		{"USSAT", "USLRD"},
		{"USPIT", "USCMH"},
		{"USEWI", "USLAX"}, // BNSF Logistics Park Chicago.
		{"USNTI", "USOAK"}, // UP Global 2.
		{"USEEU", "USCHI"}, // BNSF Logistics Park Kansas City.
		{"USV7X", "USCHI"}, // NS Croxton.
		{"USMQM", "USLAX"}, // UP Marion, across the river from Memphis.
		{"USSXT", "USLAX"}, // UP Santa Teresa.
		{"USKCK", "USLAX"}, // UP Kansas City Intermodal Terminal, Armourdale.
		{"USPHN", "USCHI"}, // CN Port Huron yard.
		{"CABRP", "CAMTR"}, // CN Brampton.
		{"CAEDM", "CAPRR"},
		{"CAREG", "CAWNP"},
		{"CADEL", "CATOR"}, // Deltaport on-dock rail.
		{"CAMNT", "CAHAL"},
		{"MXZLO", "MXGDL"}, // Manzanillo on-dock rail inland to Guadalajara.
		{"MXVER", "MXMEX"},
		{"MXATM", "MXMTY"},
		{"MXQRO", "MXMEX"},
		{"MXTLC", "MXMEX"}, // CPKC Puerta Mexico.
		{"MXSIL", "MXAGU"}, // Guanajuato Inland Port.
		{"MXSLW", "MXMTY"},
		{"MXCUU", "MXHMO"},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_to_%s", tc.origin, tc.destination), func(t *testing.T) {
			plan := PlanFrom(StationWaypoint(tc.origin)).
				ThenTo(StationWaypoint(tc.destination), ModeRail)

			result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementPlan(%s -> %s) failed: %v", tc.origin, tc.destination, err)
			}
			if len(result.Legs) != 1 {
				t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
			}
			leg := result.Legs[0]

			b5AssertStrPtr(t, leg.Feature.Properties.DistanceBasis, "rail_network", "DistanceBasis")
			if leg.Feature.Properties.DistanceWarning != nil {
				t.Fatalf("DistanceWarning = %q, want nil", *leg.Feature.Properties.DistanceWarning)
			}
			if leg.Feature.Properties.StraightLineLength == nil {
				t.Fatalf("StraightLineLength = nil, want non-nil")
			}
			if leg.Length() <= *leg.Feature.Properties.StraightLineLength {
				t.Fatalf("leg.Length() = %.3f, want > StraightLineLength %.3f", leg.Length(), *leg.Feature.Properties.StraightLineLength)
			}
		})
	}
}

func TestRailSupplement_Movement_AnchorageHasNoRailLinkToTheLower48(t *testing.T) {
	plan := PlanFrom(StationWaypoint("USANC")).
		ThenTo(StationWaypoint("USCHI"), ModeRail)

	result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(result.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(result.Legs))
	}
	leg := result.Legs[0]

	if leg.Feature.Properties.DistanceBasis != nil && *leg.Feature.Properties.DistanceBasis == "rail_network" {
		t.Fatalf("DistanceBasis = \"rail_network\", want not rail_network")
	}
	if leg.Feature.Properties.DistanceWarning == nil ||
		!strings.Contains(*leg.Feature.Properties.DistanceWarning, "No connected main line") {
		t.Fatalf("DistanceWarning = %v, want containing 'No connected main line'", leg.Feature.Properties.DistanceWarning)
	}
}

func TestRailSupplement_Movement_UnsourcedMarketsStillNeedADeclaredRailFunction(t *testing.T) {
	codes := []string{
		"USBNA", // Nashville: no source names a container terminal.
		"USBHM", // Birmingham: the NS terminal at McCalla is 31 km out.
		"USTUL", // Tulsa: only the bulk Port of Catoosa, 24 km out.
		"USRCX", // Rochelle: UP idled Global III in 2019.
		"USPQT", // Portal, North Dakota: sources describe only the border crossing.
		"MXCJS", // Ciudad Juarez: sources describe only the border crossing.
		"MXTAM", // Tampico: no source names port rail; Altamira is about 26 km out.
		"MXPBC", // Puebla: the only named terminal dates from 2005.
	}

	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			plan := PlanFrom(StationWaypoint("USCHI")).
				ThenTo(StationWaypoint(code), ModeRail)

			_, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
			assertErrIs(t, err, ErrInvalidArgument, "AdditionalLocationFunctions")
		})
	}
}
