package traderouter

import (
	"slices"
	"testing"
)

var b3BelgiumPolygon = []Coordinate{
	{Longitude: 2.5390082105781664, Latitude: 51.12935353101912},
	{Longitude: 2.658422, Latitude: 50.796848},
	{Longitude: 3.123252, Latitude: 50.780363},
	{Longitude: 4.1797570873041145, Latitude: 50.02875404340671},
	{Longitude: 4.88490130124042, Latitude: 50.15316867323778},
	{Longitude: 4.84369916664572, Latitude: 49.816903537989774},
	{Longitude: 5.367505366280012, Latitude: 49.660158663860244},
	{Longitude: 5.462583288120824, Latitude: 49.501950558185754},
	{Longitude: 5.838619986971207, Latitude: 49.60595170762344},
	{Longitude: 5.738394125385502, Latitude: 49.96328692553026},
	{Longitude: 6.412540492173664, Latitude: 50.38040683350353},
	{Longitude: 5.740262760313543, Latitude: 50.81332955689459},
	{Longitude: 5.823088307078621, Latitude: 51.12406851908984},
	{Longitude: 4.705997, Latitude: 51.474099},
	{Longitude: 3.830289, Latitude: 51.620545},
	{Longitude: 3.314971, Latitude: 51.345781},
	{Longitude: 2.5390082105781664, Latitude: 51.12935353101912},
}

func TestPortSelection_PortDatabase_LoadEmbedded_ShouldContainPorts(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	if db.Count() <= 3000 {
		t.Fatalf("expected > 3000 ports, got %d", db.Count())
	}

	leHavre, err := db.GetByCode("FRLEH")
	if err != nil {
		t.Fatalf("GetByCode(FRLEH) failed: %v", err)
	}
	if leHavre == nil {
		t.Fatal("expected FRLEH to be non-nil")
	}
	if leHavre.Name != "Le Havre" {
		t.Fatalf("expected FRLEH Name 'Le Havre', got %q", leHavre.Name)
	}

	singapore, err := db.GetByCode("SGSIN")
	if err != nil {
		t.Fatalf("GetByCode(SGSIN) failed: %v", err)
	}
	if singapore == nil {
		t.Fatal("expected SGSIN to be non-nil")
	}
	if singapore.Name != "Singapore" {
		t.Fatalf("expected SGSIN Name 'Singapore', got %q", singapore.Name)
	}
}

func TestPortSelection_QueryClosestPort_WithTerminalFilter_ShouldRespectTerminalFlag(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}
	paris := Coordinate{Longitude: 2.333333, Latitude: 48.866667}

	anyPort, err := db.QueryClosestPort(paris, false, "", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(onlyTerminals=false) failed: %v", err)
	}
	if anyPort == nil {
		t.Fatal("expected non-nil port when onlyTerminals=false")
	}

	terminalPort, err := db.QueryClosestPort(paris, true, "", "", true)
	if err != nil {
		t.Fatalf("QueryClosestPort(onlyTerminals=true) failed: %v", err)
	}
	if terminalPort == nil {
		t.Fatal("expected non-nil port when onlyTerminals=true")
	}
	if !terminalPort.IsTerminal() {
		t.Fatalf("expected terminalPort.IsTerminal() to be true for %s (TerminalFlag=%v)", terminalPort.PortCode, terminalPort.TerminalFlag)
	}
}

func TestPortSelection_AreaFeature_ContainsBrusselsPoint_ShouldBeTrue(t *testing.T) {
	brussels := Coordinate{Longitude: 4.352066635732303, Latitude: 50.85097556499499}
	areaBE, err := NewAreaFeature(b3BelgiumPolygon, "BE", nil)
	if err != nil {
		t.Fatalf("NewAreaFeature failed: %v", err)
	}

	if !areaBE.Contains(brussels) {
		t.Fatal("expected Belgium polygon to contain Brussels")
	}

	// Paris is outside Belgium
	paris := Coordinate{Longitude: 2.333333, Latitude: 48.866667}
	if areaBE.Contains(paris) {
		t.Fatal("expected Belgium polygon not to contain Paris")
	}
}

func TestPortSelection_AreaFeature_MultiRouteGeneration_ReturnsRoutesForBothPreferredPorts(t *testing.T) {
	firstPort, err := NewPortProps("FRLEH", 200, nil)
	if err != nil {
		t.Fatalf("NewPortProps(FRLEH) failed: %v", err)
	}
	secondPort, err := NewPortProps("BEANR", 250, nil)
	if err != nil {
		t.Fatalf("NewPortProps(BEANR) failed: %v", err)
	}

	areaBE, err := NewAreaFeature(b3BelgiumPolygon, "BE", []*PortProps{firstPort, secondPort})
	if err != nil {
		t.Fatalf("NewAreaFeature failed: %v", err)
	}

	portParam := NewPortParameters()
	portParam.PortsInAreasFrom = []*AreaFeature{areaBE}

	brussels := Coordinate{Longitude: 4.352066635732303, Latitude: 50.85097556499499}
	tokyo := Coordinate{Longitude: 139.67917395748216, Latitude: 35.77846652689662}

	options := NewOptions()
	options.AppendOriginDestination = false
	options.IncludePorts = true
	options.PortParameters = portParam

	routes, err := CalculateRoutes(brussels, tokyo, options)
	if err != nil {
		t.Fatalf("CalculateRoutes failed: %v", err)
	}
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(routes))
	}

	originPortCodes := make([]string, 0, len(routes))
	for _, r := range routes {
		if r.Properties.PortOrigin != nil {
			originPortCodes = append(originPortCodes, r.Properties.PortOrigin.PortCode)
		}
	}
	if !slices.Contains(originPortCodes, "FRLEH") || !slices.Contains(originPortCodes, "BEANR") {
		t.Fatalf("expected origin port codes to contain FRLEH and BEANR, got %v", originPortCodes)
	}
}

func TestPortSelection_CalculateRoute_ByPortCodes_PopulatesPortMetadata(t *testing.T) {
	route, err := CalculateByCode("FRLEH", "SGSIN", nil)
	if err != nil {
		t.Fatalf("CalculateByCode(FRLEH, SGSIN) failed: %v", err)
	}
	if route == nil {
		t.Fatal("expected non-nil route")
	}
	if route.Properties.PortOrigin == nil {
		t.Fatal("expected non-nil PortOrigin")
	}
	if route.Properties.PortOrigin.PortCode != "FRLEH" {
		t.Fatalf("expected PortOrigin.PortCode 'FRLEH', got %q", route.Properties.PortOrigin.PortCode)
	}
	if route.Properties.PortOrigin.Name != "Le Havre" {
		t.Fatalf("expected PortOrigin.Name 'Le Havre', got %q", route.Properties.PortOrigin.Name)
	}

	if route.Properties.PortDest == nil {
		t.Fatal("expected non-nil PortDest")
	}
	if route.Properties.PortDest.PortCode != "SGSIN" {
		t.Fatalf("expected PortDest.PortCode 'SGSIN', got %q", route.Properties.PortDest.PortCode)
	}
	if route.Properties.PortDest.Name != "Singapore" {
		t.Fatalf("expected PortDest.Name 'Singapore', got %q", route.Properties.PortDest.Name)
	}

	if route.Properties.Length <= 10000.0 {
		t.Fatalf("expected Length > 10000.0, got %v", route.Properties.Length)
	}
}
