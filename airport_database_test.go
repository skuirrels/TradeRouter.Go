package traderouter

import (
	"slices"
	"testing"
)

func b4AirportEntry(code, name string, coord *Coordinate, functions LocationFunctions) *UnLocode {
	return &UnLocode{
		Code:       code,
		Name:       name,
		Coordinate: coord,
		Functions:  functions,
	}
}

func TestAirportDatabase_All_KeepsTheAirportsWithACoordinateInCodeOrder(t *testing.T) {
	database, err := NewAirportDatabase([]*UnLocode{
		b4AirportEntry("GBMAN", "Manchester", &Coordinate{Longitude: -2.27, Latitude: 53.35}, FuncAirport|FuncRailTerminal),
		b4AirportEntry("GBLHR", "Heathrow Apt/London", &Coordinate{Longitude: -0.45, Latitude: 51.47}, FuncAirport),
		b4AirportEntry("GBFXT", "Felixstowe", &Coordinate{Longitude: 1.35, Latitude: 51.96}, FuncSeaPort),
		b4AirportEntry("GBXXX", "Unplaced Airport", nil, FuncAirport),
		b4AirportEntry("GBMAN", "Manchester Airport", &Coordinate{Longitude: -2.27, Latitude: 53.36}, FuncAirport),
		b4AirportEntry("gbabc", "Lower-case", &Coordinate{Longitude: -1, Latitude: 52}, FuncAirport),
	})
	if err != nil {
		t.Fatalf("NewAirportDatabase failed: %v", err)
	}

	all := database.All()
	gotCodes := make([]string, len(all))
	for i, airport := range all {
		gotCodes[i] = airport.Code
	}
	wantCodes := []string{"gbabc", "GBLHR", "GBMAN"}
	if !slices.Equal(gotCodes, wantCodes) {
		t.Fatalf("All() codes = %v, want %v", gotCodes, wantCodes)
	}
	if database.Count() != 3 {
		t.Fatalf("Count() = %d, want 3", database.Count())
	}

	gbman, err := database.GetByCode(" gbman ")
	if err != nil {
		t.Fatalf("GetByCode(\" gbman \") returned error: %v", err)
	}
	if gbman == nil {
		t.Fatalf("GetByCode(\" gbman \") returned nil")
	}
	if gbman.Name != "Manchester Airport" {
		t.Fatalf("GetByCode(\" gbman \").Name = %q, want %q (a later duplicate replaces an earlier one)", gbman.Name, "Manchester Airport")
	}

	gbfxt, err := database.GetByCode("GBFXT")
	if err != nil {
		t.Fatalf("GetByCode(\"GBFXT\") returned error: %v", err)
	}
	if gbfxt != nil {
		t.Fatalf("GetByCode(\"GBFXT\") = %+v, want nil (Felixstowe is not an airport)", gbfxt)
	}

	// All() must return a defensive copy (read-only view).
	all[0] = nil
	if database.All()[0] == nil {
		t.Fatalf("mutating slice returned by All() mutated internal database state")
	}
}

func TestAirportDatabase_Constructor_DropsAnAirportThatALaterDuplicateIsNot(t *testing.T) {
	database, err := NewAirportDatabase([]*UnLocode{
		b4AirportEntry("GBMAN", "Manchester Airport", &Coordinate{Longitude: -2.27, Latitude: 53.36}, FuncAirport),
		b4AirportEntry("GBMAN", "Manchester", &Coordinate{Longitude: -2.27, Latitude: 53.35}, FuncRailTerminal),
	})
	if err != nil {
		t.Fatalf("NewAirportDatabase failed: %v", err)
	}

	if database.Count() != 0 {
		t.Fatalf("Count() = %d, want 0", database.Count())
	}
	nearest, err := database.FindNearestAirport(Coordinate{Longitude: -2.27, Latitude: 53.36})
	if err != nil {
		t.Fatalf("FindNearestAirport returned error: %v", err)
	}
	if nearest != nil {
		t.Fatalf("FindNearestAirport = %+v, want nil", nearest)
	}
}

func TestAirportDatabase_FindNearestAirport_ReturnsTheClosest(t *testing.T) {
	database, err := NewAirportDatabase([]*UnLocode{
		b4AirportEntry("GBMAN", "Manchester Airport", &Coordinate{Longitude: -2.27, Latitude: 53.36}, FuncAirport),
		b4AirportEntry("GBLHR", "Heathrow Apt/London", &Coordinate{Longitude: -0.45, Latitude: 51.47}, FuncAirport),
	})
	if err != nil {
		t.Fatalf("NewAirportDatabase failed: %v", err)
	}

	nearLondon, err := database.FindNearestAirport(Coordinate{Longitude: -0.13, Latitude: 51.51})
	if err != nil {
		t.Fatalf("FindNearestAirport(London) returned error: %v", err)
	}
	if nearLondon == nil || nearLondon.Code != "GBLHR" {
		t.Fatalf("FindNearestAirport(London) = %+v, want GBLHR", nearLondon)
	}

	nearManchester, err := database.FindNearestAirport(Coordinate{Longitude: -2.24, Latitude: 53.48})
	if err != nil {
		t.Fatalf("FindNearestAirport(Manchester) returned error: %v", err)
	}
	if nearManchester == nil || nearManchester.Code != "GBMAN" {
		t.Fatalf("FindNearestAirport(Manchester) = %+v, want GBMAN", nearManchester)
	}
}

func TestAirportDatabase_FindNearestAirport_TakesTheLowestCodeAtASharedPosition(t *testing.T) {
	shared := Coordinate{Longitude: -88.45, Latitude: 17.54}
	database, err := NewAirportDatabase([]*UnLocode{
		b4AirportEntry("BZTZA", "Belize City Municipal", &shared, FuncAirport),
		b4AirportEntry("BZZZZ", "Further", &Coordinate{Longitude: -88.0, Latitude: 17.0}, FuncAirport),
		b4AirportEntry("BZINB", "Independence", &shared, FuncAirport),
	})
	if err != nil {
		t.Fatalf("NewAirportDatabase failed: %v", err)
	}

	atShared, err := database.FindNearestAirport(shared)
	if err != nil {
		t.Fatalf("FindNearestAirport(shared) returned error: %v", err)
	}
	if atShared == nil || atShared.Code != "BZINB" {
		t.Fatalf("FindNearestAirport(shared) = %+v, want BZINB", atShared)
	}

	nearShared, err := database.FindNearestAirport(Coordinate{Longitude: -88.46, Latitude: 17.55})
	if err != nil {
		t.Fatalf("FindNearestAirport(nearShared) returned error: %v", err)
	}
	if nearShared == nil || nearShared.Code != "BZINB" {
		t.Fatalf("FindNearestAirport(nearShared) = %+v, want BZINB", nearShared)
	}
}

func TestAirportDatabase_Engine_ListsTheEmbeddedAirportsIncludingSupplementedOnes(t *testing.T) {
	airports, err := DefaultEngine().Airports()
	if err != nil {
		t.Fatalf("DefaultEngine().Airports() failed: %v", err)
	}

	if airports.Count() != 8_762 {
		t.Fatalf("airports.Count() = %d, want 8762 (TradeRouter.Java lists the same airports)", airports.Count())
	}

	all := airports.All()
	codeSet := make(map[string]struct{}, len(all))
	for i, airport := range all {
		if !airport.IsAirport() || airport.Coordinate == nil {
			t.Fatalf("airport %q must have IsAirport()==true and non-nil Coordinate", airport.Code)
		}
		if i > 0 && !(all[i-1].Code < airport.Code) {
			t.Fatalf("airport codes not strictly ascending ordinal at index %d: %q >= %q", i, all[i-1].Code, airport.Code)
		}
		codeSet[airport.Code] = struct{}{}
	}

	for _, want := range []string{"GBLHR", "USJFK", "CNSHA", "CNNBO"} {
		if _, ok := codeSet[want]; !ok {
			t.Fatalf("embedded airports missing expected code %q", want)
		}
	}
	if _, ok := codeSet["GBFXT"]; ok {
		t.Fatalf("embedded airports unexpectedly contains GBFXT (Felixstowe is a sea port without an airport)")
	}

	nearest, err := airports.FindNearestAirport(Coordinate{Longitude: -0.4543, Latitude: 51.4700})
	if err != nil {
		t.Fatalf("FindNearestAirport(Heathrow) failed: %v", err)
	}
	if nearest == nil || nearest.Code != "GBLHR" {
		t.Fatalf("FindNearestAirport(Heathrow) = %+v, want GBLHR", nearest)
	}
}

func TestAirportDatabase_Engine_FindsEachAirportOrTheLowestCodeAtItsPosition(t *testing.T) {
	airports, err := DefaultEngine().Airports()
	if err != nil {
		t.Fatalf("DefaultEngine().Airports() failed: %v", err)
	}

	all := airports.All()
	lowestAtPosition := make(map[Coordinate]string, len(all))
	for _, airport := range all {
		pos := Coordinate{
			Longitude: airport.Coordinate.Longitude + 0.0,
			Latitude:  airport.Coordinate.Latitude + 0.0,
		}
		if _, exists := lowestAtPosition[pos]; !exists {
			lowestAtPosition[pos] = airport.Code
		}
	}

	for _, airport := range all {
		pos := Coordinate{
			Longitude: airport.Coordinate.Longitude + 0.0,
			Latitude:  airport.Coordinate.Latitude + 0.0,
		}
		nearest, err := airports.FindNearestAirport(*airport.Coordinate)
		if err != nil {
			t.Fatalf("FindNearestAirport(%s) failed: %v", airport.Code, err)
		}
		if nearest == nil || nearest.Code != lowestAtPosition[pos] {
			t.Fatalf("FindNearestAirport(%s) = %+v, want %q", airport.Code, nearest, lowestAtPosition[pos])
		}
	}

	if len(lowestAtPosition) >= airports.Count() {
		t.Fatalf("len(lowestAtPosition) = %d, want < %d (some embedded airports share a position)", len(lowestAtPosition), airports.Count())
	}
}

func TestAirportDatabase_UnLocodeDatabase_CountsOnlyTheEntriesItHolds(t *testing.T) {
	database := NewUnLocodeDatabase([]*UnLocode{
		b4AirportEntry("GBMAN", "Manchester", &Coordinate{Longitude: -2.27, Latitude: 53.35}, FuncAirport),
		b4AirportEntry("GBMAN", "Manchester Airport", &Coordinate{Longitude: -2.27, Latitude: 53.36}, FuncAirport),
	})

	if database.CountWithCoordinates() != 1 {
		t.Fatalf("CountWithCoordinates() = %d, want 1", database.CountWithCoordinates())
	}
}

func TestAirportDatabase_UnLocodeDatabase_FindsACodeGivenWithSpaces(t *testing.T) {
	database := NewUnLocodeDatabase([]*UnLocode{
		b4AirportEntry(" GBLHR ", "Heathrow Apt/London", &Coordinate{Longitude: -0.45, Latitude: 51.47}, FuncAirport),
	})

	if database.GetByCode("GBLHR") == nil {
		t.Fatalf("UnLocodeDatabase.GetByCode(\"GBLHR\") returned nil")
	}

	airports, err := AirportDatabaseFromUnLocodes(database)
	if err != nil {
		t.Fatalf("AirportDatabaseFromUnLocodes failed: %v", err)
	}
	got, err := airports.GetByCode("GBLHR")
	if err != nil {
		t.Fatalf("AirportDatabase.GetByCode(\"GBLHR\") returned error: %v", err)
	}
	if got == nil {
		t.Fatalf("AirportDatabase.GetByCode(\"GBLHR\") returned nil")
	}
}

func TestAirportDatabase_PortDatabase_AllListsEveryPortRecord(t *testing.T) {
	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}

	all := ports.All()
	if len(all) != ports.Count() {
		t.Fatalf("len(ports.All()) = %d, want %d", len(all), ports.Count())
	}

	// All() must return a defensive copy (read-only view).
	if len(all) > 0 {
		all[0] = nil
		if ports.All()[0] == nil {
			t.Fatalf("mutating slice returned by Ports.All() mutated internal database state")
		}
	}
}
