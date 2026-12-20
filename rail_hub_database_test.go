package traderouter

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func b5Hub(id, code string, lon, lat float64, name ...string) *RailHub {
	hubName := "Terminal"
	if len(name) > 0 {
		hubName = name[0]
	}
	return &RailHub{
		ID:         id,
		Name:       hubName,
		Country:    "US",
		Code:       code,
		Coordinate: Coordinate{Longitude: lon, Latitude: lat},
	}
}

func TestRailHubDatabase_All_KeepsTheOrderGivenWithALaterDuplicateInItsPlace(t *testing.T) {
	database, err := NewRailHubDatabase([]*RailHub{
		b5Hub("ntad-2", "USCHI", -87.70, 41.82, "Corwith"),
		b5Hub("ntad-10", "USLAX", -118.22, 33.80),
		b5Hub("NTAD-2", "USCHI", -87.71, 41.83, "Corwith, moved"),
	})
	if err != nil {
		t.Fatalf("NewRailHubDatabase failed: %v", err)
	}

	all := database.All()
	gotIDs := make([]string, len(all))
	for i, hub := range all {
		gotIDs[i] = hub.ID
	}
	wantIDs := []string{"NTAD-2", "ntad-10"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("All IDs = %v, want %v", gotIDs, wantIDs)
	}
	if database.Count() != 2 {
		t.Fatalf("Count = %d, want 2", database.Count())
	}

	moved, err := database.GetByID(" ntad-2 ")
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if moved == nil || moved.Name != "Corwith, moved" {
		t.Fatalf("GetByID(\" ntad-2 \") = %+v, want Name=\"Corwith, moved\"", moved)
	}

	missing, err := database.GetByID("ntad-3")
	if err != nil {
		t.Fatalf("GetByID(\"ntad-3\") returned unexpected error: %v", err)
	}
	if missing != nil {
		t.Fatalf("GetByID(\"ntad-3\") = %+v, want nil", missing)
	}

	// Verify All() returns a defensive copy (Go equivalent of ReadOnlyCollection).
	all[0] = nil
	if again := database.All(); len(again) != 2 || again[0] == nil || again[0].ID != "NTAD-2" {
		t.Fatalf("mutating slice from All() mutated database state: %+v", again)
	}
}

func TestRailHubDatabase_GetByCode_ListsEveryHubServingTheCity(t *testing.T) {
	database, err := NewRailHubDatabase([]*RailHub{
		b5Hub("ntad-1", "USCHI", -87.70, 41.82),
		b5Hub("ntad-2", "", -90.0, 35.0),
		b5Hub("ntad-3", "uschi", -87.87, 41.75),
	})
	if err != nil {
		t.Fatalf("NewRailHubDatabase failed: %v", err)
	}

	chiHubs, err := database.GetByCode(" USCHI ")
	if err != nil {
		t.Fatalf("GetByCode(\" USCHI \") failed: %v", err)
	}
	gotIDs := make([]string, len(chiHubs))
	for i, hub := range chiHubs {
		gotIDs[i] = hub.ID
	}
	wantIDs := []string{"ntad-1", "ntad-3"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("GetByCode(\" USCHI \") IDs = %v, want %v", gotIDs, wantIDs)
	}

	laxHubs, err := database.GetByCode("USLAX")
	if err != nil {
		t.Fatalf("GetByCode(\"USLAX\") failed: %v", err)
	}
	if len(laxHubs) != 0 {
		t.Fatalf("GetByCode(\"USLAX\") = %v, want empty", laxHubs)
	}
}

func TestRailHubDatabase_FindNearestRailHub_ReturnsTheClosestOrTheFirstAtASharedPosition(t *testing.T) {
	database, err := NewRailHubDatabase([]*RailHub{
		b5Hub("ntad-5", "USCHI", -87.70, 41.82),
		b5Hub("ntad-6", "USCHI", -87.70, 41.82),
		b5Hub("ntad-7", "USLAX", -118.22, 33.80),
	})
	if err != nil {
		t.Fatalf("NewRailHubDatabase failed: %v", err)
	}

	nearChi, err := database.FindNearestRailHub(Coordinate{Longitude: -87.6, Latitude: 41.9})
	if err != nil {
		t.Fatalf("FindNearestRailHub(Chicago) failed: %v", err)
	}
	if nearChi == nil || nearChi.ID != "ntad-5" {
		t.Fatalf("FindNearestRailHub(Chicago) = %+v, want ID=\"ntad-5\"", nearChi)
	}

	nearLax, err := database.FindNearestRailHub(Coordinate{Longitude: -118.0, Latitude: 34.0})
	if err != nil {
		t.Fatalf("FindNearestRailHub(LA) failed: %v", err)
	}
	if nearLax == nil || nearLax.ID != "ntad-7" {
		t.Fatalf("FindNearestRailHub(LA) = %+v, want ID=\"ntad-7\"", nearLax)
	}

	emptyDB, err := NewRailHubDatabase(nil)
	if err != nil {
		t.Fatalf("NewRailHubDatabase(nil) failed: %v", err)
	}
	emptyRes, err := emptyDB.FindNearestRailHub(Coordinate{Longitude: 0, Latitude: 0})
	if err != nil {
		t.Fatalf("empty FindNearestRailHub failed: %v", err)
	}
	if emptyRes != nil {
		t.Fatalf("empty FindNearestRailHub = %+v, want nil", emptyRes)
	}
}

func TestRailHubDatabase_Engine_ListsTheEmbeddedUsTerminals(t *testing.T) {
	hubs, err := DefaultEngine().RailHubs()
	if err != nil {
		t.Fatalf("DefaultEngine().RailHubs() failed: %v", err)
	}

	if hubs.Count() != 241 {
		t.Fatalf("hubs.Count() = %d, want 241 (TradeRouter.Java lists the same rail hubs)", hubs.Count())
	}

	seen := make(map[string]struct{}, hubs.Count())
	for _, hub := range hubs.All() {
		if hub.Country != "US" || hub.Code == "" || !strings.HasPrefix(hub.ID, "ntad-") {
			t.Fatalf("unexpected hub entry: %+v", hub)
		}
		if _, dup := seen[hub.ID]; dup {
			t.Fatalf("duplicate hub ID: %s", hub.ID)
		}
		seen[hub.ID] = struct{}{}
	}

	chiHubs, err := hubs.GetByCode("USCHI")
	if err != nil {
		t.Fatalf("GetByCode(\"USCHI\") failed: %v", err)
	}
	foundCorwith := false
	for _, hub := range chiHubs {
		if hub.Name == "Chicago, IL - Corwith" {
			foundCorwith = true
			break
		}
	}
	if !foundCorwith {
		t.Fatalf("GetByCode(\"USCHI\") did not contain \"Chicago, IL - Corwith\"")
	}

	ntad93, err := hubs.GetByID("ntad-93")
	if err != nil {
		t.Fatalf("GetByID(\"ntad-93\") failed: %v", err)
	}
	if ntad93 == nil || ntad93.Railroads != "BNSF" {
		t.Fatalf("GetByID(\"ntad-93\") = %+v, want Railroads=\"BNSF\"", ntad93)
	}

	nearest, err := hubs.FindNearestRailHub(Coordinate{Longitude: -87.709, Latitude: 41.820})
	if err != nil {
		t.Fatalf("FindNearestRailHub failed: %v", err)
	}
	if nearest == nil || nearest.ID != "ntad-93" {
		t.Fatalf("FindNearestRailHub(-87.709, 41.820) = %+v, want ID=\"ntad-93\"", nearest)
	}
}

func TestRailHubDatabase_Engine_GivesEachHubTheCodeOfItsCityNotOfItsAirport(t *testing.T) {
	hubs, err := DefaultEngine().RailHubs()
	if err != nil {
		t.Fatalf("DefaultEngine().RailHubs() failed: %v", err)
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	airportPattern := regexp.MustCompile(`(?i)\b(apt|airport)\b`)
	for _, hub := range hubs.All() {
		record := unLocodes.GetByCode(hub.Code)
		if record == nil {
			t.Fatalf("%s: UN/LOCODE %s not found", hub.ID, hub.Code)
		}
		if airportPattern.MatchString(record.Name) {
			t.Fatalf("%s: UN/LOCODE %s resolves to airport %q", hub.ID, hub.Code, record.Name)
		}
	}

	ntad224, err := hubs.GetByID("ntad-224")
	if err != nil || ntad224 == nil {
		t.Fatalf("GetByID(\"ntad-224\") failed: hub=%+v err=%v", ntad224, err)
	}
	if ntad224.Code != "USSTP" {
		t.Fatalf("ntad-224 Code = %q, want \"USSTP\" (NTAD's St. Paul is UNECE's Saint Paul, not South Saint Paul)", ntad224.Code)
	}

	ntad127, err := hubs.GetByID("ntad-127")
	if err != nil || ntad127 == nil {
		t.Fatalf("GetByID(\"ntad-127\") failed: hub=%+v err=%v", ntad127, err)
	}
	if ntad127.Code != "USEWR" {
		t.Fatalf("ntad-127 Code = %q, want \"USEWR\" (UNECE's Port Elizabeth, NJ is a town 168 km south of the Elizabeth Marine Terminal)", ntad127.Code)
	}
}
