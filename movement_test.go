package traderouter

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

const b7ShanghaiMovement = "Pickup GBLGW to Port GBFXT Road\n" +
	"Port GBFXT to Port CNSHG Sea\n" +
	"Delivery from port CNSHG to place CNSHZ Road"

// AUMRS is Melrose, an inland South Australian town 800 km from Melbourne, so its delivery leg is by road.
const b7MelbourneMovement = "Pickup GBLGW to Port GBFXT Road\n" +
	"Port GBFXT to Port SGSIN Sea\n" +
	"Port SGSIN to Port AUMEL Sea\n" +
	"Delivery from port AUMEL to place AUMRS Road"

// Real coordinates for codes UNECE publishes without any, used only to exercise caller overrides.
var b7ExtraPlaces = map[string]Coordinate{
	"GBLON": {Longitude: -0.1276, Latitude: 51.5072},   // London
	"AUDND": {Longitude: 145.2100, Latitude: -37.9900}, // Dandenong
}

type b7CountingResolverEntry struct {
	code  string
	coord Coordinate
}

type b7CountingResolver struct {
	entries []b7CountingResolverEntry
	calls   int
}

func (r *b7CountingResolver) TryResolve(code string) (Coordinate, string, bool) {
	r.calls++
	for _, e := range r.entries {
		if strings.EqualFold(e.code, code) {
			return e.coord, "", true
		}
	}
	return Coordinate{}, "", false
}

type b7StubResolverEntry struct {
	code  string
	coord Coordinate
	name  string
}

type b7StubResolver struct {
	entries []b7StubResolverEntry
}

func (r *b7StubResolver) TryResolve(code string) (Coordinate, string, bool) {
	for _, e := range r.entries {
		if strings.EqualFold(e.code, code) {
			return e.coord, e.name, true
		}
	}
	return Coordinate{}, "", false
}

func TestMovement_Parser_ParsesPickupMainAndDeliveryLines(t *testing.T) {
	legs, err := ParseMovement(b7ShanghaiMovement)
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	if len(legs) != 3 {
		t.Fatalf("len(legs) = %d, want 3", len(legs))
	}

	if legs[0].Kind != LegPickup || legs[0].Mode != ModeRoad || legs[0].From.Code != "GBLGW" || legs[0].To.Code != "GBFXT" {
		t.Fatalf("unexpected legs[0]: %+v", legs[0])
	}
	if legs[1].Kind != LegMain || legs[1].Mode != ModeSea || legs[1].From.Code != "GBFXT" || legs[1].To.Code != "CNSHG" {
		t.Fatalf("unexpected legs[1]: %+v", legs[1])
	}
	if legs[2].Kind != LegDelivery || legs[2].Mode != ModeRoad || legs[2].From.Code != "CNSHG" || legs[2].To.Code != "CNSHZ" {
		t.Fatalf("unexpected legs[2]: %+v", legs[2])
	}
}

func TestMovement_Parser_RejectsMalformedLineWithLineNumber(t *testing.T) {
	text := "Port GBFXT to Port SGSIN Sea\nthis is not a leg"

	_, err := ParseMovement(text)
	if !errors.Is(err, ErrFormat) || !strings.HasPrefix(err.Error(), "Line 2") {
		t.Fatalf("expected Format error starting with 'Line 2', got %v", err)
	}
}

func TestMovement_ThreeLegs_RoadIsStraightAndSeaIsRouted(t *testing.T) {
	result, err := CalculateMovementText(b7ShanghaiMovement, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	if len(result.Legs) != 3 {
		t.Fatalf("len(result.Legs) = %d, want 3", len(result.Legs))
	}
	if result.Units != "km" {
		t.Fatalf("result.Units = %q, want km", result.Units)
	}

	pickup := result.Legs[0]
	if pickup.Leg.Mode != ModeRoad {
		t.Fatalf("pickup.Leg.Mode = %v, want ModeRoad", pickup.Leg.Mode)
	}
	if got := len(pickup.Feature.Geometry.Positions()); got != 2 {
		t.Fatalf("pickup geometry positions = %d, want 2", got)
	}
	if pickup.Length() < 160.0 || pickup.Length() > 210.0 {
		t.Fatalf("pickup.Length() = %v, want [160, 210]", pickup.Length())
	}
	if pickup.Feature.Properties.DistanceBasis == nil || *pickup.Feature.Properties.DistanceBasis != "circuity_estimate" {
		t.Fatalf("pickup DistanceBasis = %v, want circuity_estimate", pickup.Feature.Properties.DistanceBasis)
	}
	almostEqual(t, pickup.DurationHours(), pickup.Length()/60.0, 1e-6, "pickup.DurationHours")
	if pickup.To.Port == nil || pickup.To.Port.Name != "Felixstowe" {
		t.Fatalf("pickup.To.Port = %+v, want Felixstowe", pickup.To.Port)
	}

	main := result.Legs[1]
	if main.Leg.Mode != ModeSea {
		t.Fatalf("main.Leg.Mode = %v, want ModeSea", main.Leg.Mode)
	}
	if got := len(main.Feature.Geometry.Positions()); got <= 20 {
		t.Fatalf("main geometry positions = %d, want > 20", got)
	}
	if main.Feature.Properties.PortOrigin == nil || main.Feature.Properties.PortOrigin.PortCode != "GBFXT" {
		t.Fatalf("main PortOrigin = %+v, want GBFXT", main.Feature.Properties.PortOrigin)
	}
	if main.To.Label() != "CNSHG" {
		t.Fatalf("main.To.Label() = %q, want CNSHG", main.To.Label())
	}
	if main.To.Source != "unlocode" {
		t.Fatalf("main.To.Source = %q, want unlocode", main.To.Source)
	}
	if main.To.Name != "Shanghai Pt" {
		t.Fatalf("main.To.Name = %q, want Shanghai Pt", main.To.Name)
	}
	if main.To.Port != nil {
		t.Fatalf("main.To.Port = %+v, want nil", main.To.Port)
	}
	if main.Feature.Properties.PortDest != nil {
		t.Fatalf("main.Feature.Properties.PortDest = %+v, want nil", main.Feature.Properties.PortDest)
	}
	if main.Length() < 19000.0 || main.Length() > 20500.0 {
		t.Fatalf("Felixstowe to Shanghai via Suez: main.Length() = %v, want [19000, 20500]", main.Length())
	}

	delivery := result.Legs[2]
	if delivery.Leg.Kind != LegDelivery {
		t.Fatalf("delivery.Leg.Kind = %v, want LegDelivery", delivery.Leg.Kind)
	}
	if delivery.Length() <= 0.0 {
		t.Fatalf("delivery.Length() = %v, want > 0", delivery.Length())
	}

	var sumLen, sumDur float64
	for _, l := range result.Legs {
		sumLen += l.Length()
		sumDur += l.DurationHours()
	}
	almostEqual(t, result.TotalLength, sumLen, 1e-6, "TotalLength")
	almostEqual(t, result.TotalDurationHours, sumDur, 1e-6, "TotalDurationHours")
	almostEqual(t, result.LengthByMode[ModeSea], main.Length(), 1e-6, "LengthByMode[Sea]")
	almostEqual(t, result.LengthByMode[ModeRoad], pickup.Length()+delivery.Length(), 1e-6, "LengthByMode[Road]")
}

func TestMovement_FourLegs_ProducesFeatureCollectionWithLegMetadata(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	if len(result.Legs) != 4 {
		t.Fatalf("len(result.Legs) = %d, want 4", len(result.Legs))
	}
	seaCount := 0
	for _, l := range result.Legs {
		if l.Leg.Mode == ModeSea {
			seaCount++
		}
	}
	if seaCount != 2 {
		t.Fatalf("seaCount = %d, want 2", seaCount)
	}

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var root struct {
		Type     string `json:"type"`
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if root.Type != "FeatureCollection" {
		t.Fatalf("type = %q, want FeatureCollection", root.Type)
	}
	if len(root.Features) != 4 {
		t.Fatalf("len(features) = %d, want 4", len(root.Features))
	}

	second := root.Features[1].Properties
	if int(second["leg"].(float64)) != 2 {
		t.Fatalf("second.leg = %v, want 2", second["leg"])
	}
	if second["mode"] != "sea" {
		t.Fatalf("second.mode = %v, want sea", second["mode"])
	}
	if second["kind"] != "main" {
		t.Fatalf("second.kind = %v, want main", second["kind"])
	}
	if second["from"] != "GBFXT" {
		t.Fatalf("second.from = %v, want GBFXT", second["from"])
	}
	if second["to"] != "SGSIN" {
		t.Fatalf("second.to = %v, want SGSIN", second["to"])
	}

	if int(root.Properties["legs"].(float64)) != 4 {
		t.Fatalf("properties.legs = %v, want 4", root.Properties["legs"])
	}
	almostEqual(t, root.Properties["total_length"].(float64), result.TotalLength, 1e-6, "properties.total_length")
}

func TestMovement_ConsecutiveLegsJoinEndToEnd(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	for i := 0; i < len(result.Legs)-1; i++ {
		p1 := result.Legs[i].Feature.Geometry.Positions()
		p2 := result.Legs[i+1].Feature.Geometry.Positions()
		end := p1[len(p1)-1]
		start := p2[0]
		almostEqual(t, start[0], end[0], 1e-9, fmt.Sprintf("leg %d lon must start where leg %d ends", i+2, i+1))
		almostEqual(t, start[1], end[1], 1e-9, fmt.Sprintf("leg %d lat must start where leg %d ends", i+2, i+1))
	}
}

func TestMovement_ShortSeaLegSnappingToOneNode_StillHasLength(t *testing.T) {
	// Melbourne port and Altona, 10 km away, snap to the same Marnet node.
	req := NewMovementRequest(
		&MovementLeg{
			From: LocationFromCoordinate(Coordinate{Longitude: 144.95, Latitude: -37.84}, "Melbourne water"),
			To:   LocationFromCoordinate(Coordinate{Longitude: 144.82, Latitude: -37.86}, "Altona water"),
			Mode: ModeSea,
		},
	)
	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	leg := result.Legs[0]
	if got := len(leg.Feature.Geometry.Positions()); got < 2 {
		t.Fatalf("positions len = %d, want >= 2", got)
	}
	if leg.Length() < 5.0 || leg.Length() > 60.0 {
		t.Fatalf("leg.Length() = %v, want [5, 60]", leg.Length())
	}
	if leg.DurationHours() <= 0.0 {
		t.Fatalf("leg.DurationHours() = %v, want > 0", leg.DurationHours())
	}
}

func TestMovement_UnknownCodeWithoutCoordinate_ThrowsNamingTheCode(t *testing.T) {
	_, err := CalculateMovementText("Pickup XXZZZ to Port GBFXT Road", nil, nil, nil, nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	if !strings.Contains(err.Error(), "XXZZZ") || !strings.Contains(err.Error(), "neither") {
		t.Fatalf("unexpected error: %q", err.Error())
	}
}

func TestMovement_CodeKnownToUnLocodeButUncoordinated_ThrowsWithItsName(t *testing.T) {
	// Indooroodilly has no coordinate in UNECE or a verified supplement, and is not in the port list.
	_, err := CalculateMovementText("Delivery from port AEJEA to place AEIND Road", nil, nil, nil, nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "AEIND") || !strings.Contains(msg, "Indooroodilly") || !strings.Contains(msg, "no coordinates") {
		t.Fatalf("unexpected error: %q", msg)
	}
}

func TestMovement_SupplementedCoordinates_ResolveWithTheirSource(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}

	gatwick := unLocodes.GetByCode("GBLGW")
	if gatwick == nil || gatwick.Coordinate == nil {
		t.Fatalf("the supplement file fills Gatwick: got %+v", gatwick)
	}
	if !strings.HasPrefix(gatwick.CoordinateSource, "Wikipedia") {
		t.Fatalf("gatwick.CoordinateSource = %q, want prefix Wikipedia", gatwick.CoordinateSource)
	}

	melrose := unLocodes.GetByCode("AUMRS")
	if melrose == nil || melrose.Coordinate == nil {
		t.Fatalf("melrose not found")
	}
	almostEqual(t, melrose.Coordinate.Latitude, -32.817, 0.01, "Melrose is in South Australia, not near Melbourne")

	guildford := unLocodes.GetByCode("GBGDD")
	wantGuildford := Coordinate{Longitude: -0.577344, Latitude: 51.234683}
	if guildford == nil || guildford.Coordinate == nil || *guildford.Coordinate != wantGuildford {
		t.Fatalf("guildford.Coordinate = %v, want %v", guildford.Coordinate, wantGuildford)
	}
	if !strings.HasPrefix(guildford.CoordinateSource, "OpenStreetMap Wiki") {
		t.Fatalf("guildford.CoordinateSource = %q, want prefix OpenStreetMap Wiki", guildford.CoordinateSource)
	}

	resolvedGuildford, err := Locate("GBGDD")
	if err != nil {
		t.Fatalf("Locate(GBGDD) failed: %v", err)
	}
	if resolvedGuildford.Name != "Guildford" || resolvedGuildford.Coordinate != wantGuildford || resolvedGuildford.Source != "unlocode" {
		t.Fatalf("unexpected resolvedGuildford: %+v", resolvedGuildford)
	}

	if sgsin := unLocodes.GetByCode("SGSIN"); sgsin == nil || sgsin.CoordinateSource != "UNECE" {
		t.Fatalf("SGSIN CoordinateSource = %+v, want UNECE", sgsin)
	}
}

func TestMovement_SupplementedPortCoordinates_PlaceTangerMedAndMontrealAtTheirPorts(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}

	// Tanger Med is in neither UNECE's coordinates nor the port list, so movements could not place it by code.
	tangerMed := unLocodes.GetByCode("MAPTM")
	wantTanger := Coordinate{Longitude: -5.52071, Latitude: 35.87498}
	if tangerMed == nil || tangerMed.Coordinate == nil || *tangerMed.Coordinate != wantTanger {
		t.Fatalf("MAPTM coordinate = %+v, want %v", tangerMed, wantTanger)
	}
	if !strings.HasPrefix(tangerMed.CoordinateSource, "Wikipedia, Tanger Med") {
		t.Fatalf("MAPTM CoordinateSource = %q", tangerMed.CoordinateSource)
	}
	locMAPTM, err := Locate("MAPTM")
	if err != nil || locMAPTM.Source != "unlocode" {
		t.Fatalf("Locate(MAPTM) = %+v, err=%v", locMAPTM, err)
	}

	// Montreal gains a UN/LOCODE position, but the port list agrees on the name and still places the code.
	camtr := unLocodes.GetByCode("CAMTR")
	wantMontreal := Coordinate{Longitude: -73.530, Latitude: 45.547}
	if camtr == nil || camtr.Coordinate == nil || *camtr.Coordinate != wantMontreal {
		t.Fatalf("CAMTR coordinate = %+v, want %v", camtr, wantMontreal)
	}
	locCAMTR, err := Locate("CAMTR")
	if err != nil || locCAMTR.Source != "ports" {
		t.Fatalf("Locate(CAMTR) = %+v, err=%v", locCAMTR, err)
	}

	plan := PlanFrom(PortWaypoint("MAPTM")).ThenTo(PortWaypoint("CAMTR"), ModeSea)
	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 || res.Legs[0].Length() < 5800.0 || res.Legs[0].Length() > 6400.0 {
		t.Fatalf("MAPTM->CAMTR length = %v, want [5800, 6400]", res.Legs[0].Length())
	}
}

func TestMovement_GeoNamesSupplement_ResolvesLightwaterByUnLocode(t *testing.T) {
	database, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}
	lightwater := database.GetByCode("GBLGE")
	wantCoord := Coordinate{Longitude: -0.67147, Latitude: 51.34846}
	if lightwater == nil || lightwater.Name != "Lightwater" || lightwater.Coordinate == nil || *lightwater.Coordinate != wantCoord {
		t.Fatalf("unexpected lightwater: %+v", lightwater)
	}
	if lightwater.CoordinateSource != "GeoNames (geonameId 7116406)" {
		t.Fatalf("CoordinateSource = %q, want 'GeoNames (geonameId 7116406)'", lightwater.CoordinateSource)
	}

	resolved, err := Locate("GBLGE")
	if err != nil {
		t.Fatalf("Locate(GBLGE) failed: %v", err)
	}
	if resolved.Source != "unlocode" || resolved.Coordinate != wantCoord {
		t.Fatalf("unexpected resolved: %+v", resolved)
	}
	if database.CountWithCoordinates() != 113543 {
		t.Fatalf("CountWithCoordinates = %d, want 113543", database.CountWithCoordinates())
	}
}

func TestMovement_Supplement_ReplacesWrongUneceLongitude(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}

	// UNECE lists Hedehusene, Denmark at 5539N 12120E, in north-east China.
	hedehusene := unLocodes.GetByCode("DKHHS")
	wantCoord := Coordinate{Longitude: 12.19827, Latitude: 55.64951}
	if hedehusene == nil || hedehusene.Coordinate == nil || *hedehusene.Coordinate != wantCoord {
		t.Fatalf("DKHHS = %+v, want %v", hedehusene, wantCoord)
	}
	if !strings.HasPrefix(hedehusene.CoordinateSource, "GeoNames, Hedehusene, geonameId 2620587") {
		t.Fatalf("DKHHS CoordinateSource = %q", hedehusene.CoordinateSource)
	}
	locDKHHS, err := Locate("DKHHS")
	if err != nil || locDKHHS.Coordinate != wantCoord {
		t.Fatalf("Locate(DKHHS) = %+v, err=%v", locDKHHS, err)
	}

	// A flipped sign (Luque, Paraguay, published in the northern hemisphere) and swapped latitude and longitude.
	almostEqual(t, unLocodes.GetByCode("PYLUQ").Coordinate.Latitude, -25.27, 0.01, "PYLUQ lat")
	almostEqual(t, unLocodes.GetByCode("DEGKO").Coordinate.Latitude, 52.17, 0.01, "DEGKO lat")
	if unLocodes.CountWithCoordinates() != 113543 {
		t.Fatalf("CountWithCoordinates = %d, want 113543", unLocodes.CountWithCoordinates())
	}
}

func TestMovement_PortLabelAtANamedAirportCodeUsesThePortListPort(t *testing.T) {
	// The port list calls CNTSN Tianjin, while embedded UN/LOCODE records Tianjin Binhai airport. A port
	// waypoint on a sea leg means the port.
	res, err := CalculateMovementText("Port FRLEH to Port CNTSN Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("len(res.Legs) = %d, want 1", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.To.Source != "ports" {
		t.Fatalf("leg.To.Source = %q, want ports", leg.To.Source)
	}
	if leg.To.Port == nil || leg.To.Port.Name != "Tianjin" {
		t.Fatalf("leg.To.Port = %+v, want Tianjin", leg.To.Port)
	}
}

func TestMovement_RejectsPortLabelWhenUnLocodeSaysAirportOnly(t *testing.T) {
	// Kansas City International has no port-list record, so a port waypoint there is still rejected.
	_, err := CalculateMovementText("Port FRLEH to Port USMCI Sea", nil, nil, nil, nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "USMCI") || !strings.Contains(msg, "declared as Port") || !strings.Contains(msg, "airport") {
		t.Fatalf("unexpected error: %q", msg)
	}
}

func TestMovement_AcceptsSeaPortConfirmedBySupplement(t *testing.T) {
	codes := []string{
		"BRALU", // Alumar, Sao Luis: UN/LOCODE records only a road terminal
		"CADCN", // Duncan Bay, Campbell River: UN/LOCODE records only a road terminal
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}

	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			if rec := unLocodes.GetByCode(code); rec == nil || !rec.IsSeaPort() {
				t.Fatalf("%s should be IsSeaPort=true", code)
			}

			plan := PlanFrom(PortWaypoint("NLRTM")).ThenTo(PortWaypoint(code), ModeSea)
			result, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementPlan failed: %v", err)
			}

			dest := result.Legs[0].To
			if dest.Source != "ports" {
				t.Fatalf("dest.Source = %q, want ports", dest.Source)
			}
			if dest.Port == nil || dest.Port.PortCode != code {
				t.Fatalf("dest.Port = %+v, want PortCode %s", dest.Port, code)
			}
			if result.Legs[0].Length() <= 0.0 {
				t.Fatalf("length = %v, want > 0", result.Legs[0].Length())
			}
		})
	}
}

// UN/LOCODE files each without the sea-port function: the airport for most, a road terminal for Ebeye and the
// Port of Palm Beach, and no recorded function for Palmeira and Sal Rei. The supplement cites a harbour at each.
func TestMovement_HarbourTownConfirmedBySupplementCanEndASeaLeg(t *testing.T) {
	cases := []struct {
		code   string
		source string
	}{
		{"CUMOA", "ports"},    // Moa, Cuba: a port-list record, so its position stands.
		{"IDNAM", "ports"},    // Namlea, Buru.
		{"COADZ", "unlocode"}, // San Andres Island; the port list's COADZ lies 1,000 km east, a namesake.
		{"PMMQC", "unlocode"}, // Miquelon.
		{"IDSXK", "unlocode"}, // Saumlaki.
		{"GLJNS", "unlocode"}, // Narsaq.
		{"BSBIM", "unlocode"}, // Bimini.
		{"MHQEE", "unlocode"}, // Ebeye.
		{"CVPAL", "unlocode"}, // Palmeira, Sal.
		{"CVSAR", "unlocode"}, // Sal Rei, Boa Vista.
		{"USPBC", "unlocode"}, // Port of Palm Beach: UN/LOCODE records only a road terminal.
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			rec := unLocodes.GetByCode(tc.code)
			if rec == nil || !rec.IsSeaPort() {
				t.Fatalf("%s should be IsSeaPort=true", tc.code)
			}

			res, err := CalculateMovementText(fmt.Sprintf("Port NLRTM to Port %s Sea", tc.code), nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}
			if len(res.Legs) != 1 {
				t.Fatalf("len(Legs) = %d, want 1", len(res.Legs))
			}
			leg := res.Legs[0]
			if leg.To.Source != tc.source {
				t.Fatalf("leg.To.Source = %q, want %q", leg.To.Source, tc.source)
			}
			if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "maritime_network" {
				t.Fatalf("DistanceBasis = %v, want maritime_network", leg.Feature.Properties.DistanceBasis)
			}
			if leg.Length() <= 0.0 {
				t.Fatalf("leg.Length() = %v, want > 0", leg.Length())
			}
		})
	}
}

func TestMovement_ReviewedSupplementRowPlacesSeaPort(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"ISSAU", -19.6458, 65.7566}, // Saudarkrokur harbour, Iceland.
		{"JPCHF", 131.0133, 34.0186}, // Chofu Wharf, Shimonoseki, not Chofu in Tokyo.
		{"USPBC", -80.0511, 26.7669}, // Port of Palm Beach, Riviera Beach, not Paradise Port 13 km north.
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			res, err := CalculateMovementText(fmt.Sprintf("Port %s to Port NLRTM Sea", tc.code), nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}
			leg := res.Legs[0]
			dist, err := DistanceKm(leg.From.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if dist >= 0.5 {
				t.Fatalf("distance = %v km, want < 0.5 km", dist)
			}
			if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "maritime_network" {
				t.Fatalf("DistanceBasis = %v, want maritime_network", leg.Feature.Properties.DistanceBasis)
			}
		})
	}
}

func TestMovement_AntwerpChurchillTerminalCanEndASeaLeg(t *testing.T) {
	// UN/LOCODE records only the multimodal function for the Churchilldok terminal; it is not in the port list.
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}
	rec := unLocodes.GetByCode("BEANT")
	if rec == nil || rec.Functions != (FuncSeaPort|FuncMultimodal) {
		t.Fatalf("BEANT Functions = %v, want FuncSeaPort|FuncMultimodal", rec)
	}

	res, err := CalculateMovementText("CNSGH to BEANT Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}
	leg := res.Legs[0]
	if leg.To.Source != "unlocode" {
		t.Fatalf("leg.To.Source = %q, want unlocode", leg.To.Source)
	}
	dist, err := DistanceKm(leg.To.Coordinate, Coordinate{Longitude: 4.367, Latitude: 51.283})
	if err != nil {
		t.Fatalf("DistanceKm failed: %v", err)
	}
	if dist >= 2.0 {
		t.Fatalf("distance = %v km, want < 2.0 km", dist)
	}
	if leg.Length() < 18000.0 || leg.Length() > 22000.0 {
		t.Fatalf("leg.Length() = %v, want [18000, 22000]", leg.Length())
	}
}

func TestMovement_StillRejectsInlandPortListRecordAsSeaPort(t *testing.T) {
	// Calgary is in the port list as an inland terminal 650 km from the nearest lane point.
	plan := PlanFrom(PortWaypoint("USSEA")).ThenTo(PortWaypoint("CACAL"), ModeSea)
	_, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument, got %v", err)
	}
	if !strings.Contains(err.Error(), "CACAL") || !strings.Contains(err.Error(), "declared as Port") {
		t.Fatalf("unexpected error: %q", err.Error())
	}
}

func TestMovement_ResolvesAirportsAndPortsFromUnLocodeWithoutCallerCoordinates(t *testing.T) {
	// Heathrow and the Port of Shanghai both carry coordinates in UN/LOCODE; Felixstowe comes from the port list.
	result, err := CalculateMovementText("Airport GBLHR to Port GBFXT Road\nPort GBFXT to Port CNSHG Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	heathrow := result.Legs[0].From
	if heathrow.Source != "unlocode" || heathrow.Name != "Heathrow Apt/London" {
		t.Fatalf("unexpected heathrow: %+v", heathrow)
	}
	almostEqual(t, heathrow.Coordinate.Longitude, -0.45, 0.01, "heathrow lon")

	felixstowe := result.Legs[0].To
	if felixstowe.Source != "ports" || felixstowe.Port == nil {
		t.Fatalf("unexpected felixstowe: %+v", felixstowe)
	}

	shanghai := result.Legs[1].To
	if shanghai.Source != "unlocode" {
		t.Fatalf("shanghai.Source = %q, want unlocode", shanghai.Source)
	}
	almostEqual(t, shanghai.Coordinate.Latitude, 30.63, 0.01, "Shanghai Pt in UN/LOCODE is the Yangshan area")

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}
	if unLocodes.Count() <= 100000 {
		t.Fatalf("UnLocodes.Count() = %d, want > 100000", unLocodes.Count())
	}
	if unLocodes.CountWithCoordinates() <= 80000 {
		t.Fatalf("UnLocodes.CountWithCoordinates() = %d, want > 80000", unLocodes.CountWithCoordinates())
	}
}

func TestMovement_UsesResolverForUnknownCodes(t *testing.T) {
	// XXLON is in neither embedded list, so only the resolver can place it.
	legs, err := ParseMovement("Pickup XXLON to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.Resolver = &b7StubResolver{
		entries: []b7StubResolverEntry{{"XXLON", b7ExtraPlaces["GBLON"], "London"}},
	}

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	if result.Legs[0].From.Source != "resolver" {
		t.Fatalf("Source = %q, want resolver", result.Legs[0].From.Source)
	}
	if result.Legs[0].From.Name != "London" {
		t.Fatalf("Name = %q, want London", result.Legs[0].From.Name)
	}
	if result.Legs[0].Length() < 130.0 || result.Legs[0].Length() > 170.0 {
		t.Fatalf("Length = %v, want [130, 170]", result.Legs[0].Length())
	}
}

func TestMovement_HonoursUnitsAndModeSpeeds(t *testing.T) {
	req := NewMovementRequest(
		&MovementLeg{
			From: LocationFromCoordinate(b7ExtraPlaces["GBLON"], "London"),
			To:   LocationFromCoordinate(Coordinate{Longitude: 1.3108, Latitude: 51.9630}, "Felixstowe"),
			Mode: ModeRail,
			Kind: LegPickup,
		},
	)
	opts := NewOptions()
	opts.Units = UnitNauticalMiles
	req.SeaOptions = opts
	req.SpeedsKmh[ModeRail] = 100.0

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	if result.Units != "naut" {
		t.Fatalf("Units = %q, want naut", result.Units)
	}
	expectedHours := result.Legs[0].Length() / (100.0 * 0.539956803)
	almostEqual(t, result.Legs[0].DurationHours(), expectedHours, 1e-6, "DurationHours")
}

func TestMovement_Parser_ReportsRealLineNumberWhenBlankLinesPrecedeTheBadLine(t *testing.T) {
	text := "Port GBFXT to Port SGSIN Sea\r\n\r\n\r\nthis is not a leg"

	_, err := ParseMovement(text)
	if !errors.Is(err, ErrFormat) || !strings.HasPrefix(err.Error(), "Line 4") {
		t.Fatalf("expected Format error starting with 'Line 4', got %v", err)
	}
}

func TestMovement_Parser_RejectsUnknownModeInsteadOfGuessing(t *testing.T) {
	_, err := ParseMovement("Port GBFXT to Port SGSIN Barge")
	assertErrIs(t, err, ErrFormat, "Barge")
}

func TestMovement_Parser_AcceptsModeSynonymsAndLowerCaseCodes(t *testing.T) {
	legs, err := ParseMovement("pickup gblgw to port gbfxt truck\nport gbfxt to port sgsin vessel")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	if legs[0].Mode != ModeRoad || legs[0].From.Code != "GBLGW" || legs[1].Mode != ModeSea {
		t.Fatalf("unexpected parsed legs: %+v, %+v", legs[0], legs[1])
	}
}

func TestMovement_BlockedSeaLeg_ThrowsNamingTheLeg(t *testing.T) {
	// Singapore to Piraeus with Suez and Gibraltar closed has no route; the coordinate-only destination
	// also exercises LocationFromCoordinate.
	opts := NewOptions()
	opts.AddRestrictions(PassageSuez, PassageGibraltar)
	req := NewMovementRequest(
		&MovementLeg{
			From: b7MustLocCode(t, "SGSIN"),
			To:   LocationFromCoordinate(Coordinate{Longitude: 23.62904, Latitude: 37.94056}, "Piraeus"),
			Mode: ModeSea,
		},
	)
	req.SeaOptions = opts

	_, err := DefaultEngine().CalculateMovement(req)
	if !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected ErrInvalidOperation, got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "Leg 1") || !strings.Contains(err.Error(), "Piraeus") {
		t.Fatalf("unexpected error: %q", err.Error())
	}
}

func TestMovement_InvalidSuppliedCoordinate_ThrowsForStraightLegs(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLON to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.Coordinates["GBLON"] = Coordinate{Longitude: -0.19, Latitude: 951.1}

	_, err = DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrInvalidArgument, "Latitude")
}

func TestMovement_LowerCaseCoordinateKeys_Resolve(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLON to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.Coordinates["gblon"] = b7ExtraPlaces["GBLON"]

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if result.Legs[0].From.Source != "coordinates" {
		t.Fatalf("Source = %q, want coordinates", result.Legs[0].From.Source)
	}
	if result.Legs[0].Length() < 130.0 || result.Legs[0].Length() > 170.0 {
		t.Fatalf("Length = %v, want [130, 170]", result.Legs[0].Length())
	}
}

func TestMovement_SeaSpeedInSpeedsKmh_IsRejected(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.SpeedsKmh[ModeSea] = 30.0

	_, err = DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrInvalidArgument, "SpeedKnots")
}

func TestMovement_ResolverDoesNotOverrideEmbeddedPortCoordinates(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.Resolver = &b7StubResolver{
		entries: []b7StubResolverEntry{{"GBFXT", Coordinate{Longitude: 100.0, Latitude: 0.0}, "Wrong place"}},
	}

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("Ports failed: %v", err)
	}
	felixstowe, err := ports.GetByCode("GBFXT")
	if err != nil || felixstowe == nil {
		t.Fatalf("GetByCode(GBFXT) failed: %v", err)
	}
	if result.Legs[0].From.Coordinate != felixstowe.Coordinate {
		t.Fatalf("Coordinate = %v, want %v", result.Legs[0].From.Coordinate, felixstowe.Coordinate)
	}
	if result.Legs[0].From.Name != "Felixstowe" {
		t.Fatalf("Name = %q, want Felixstowe", result.Legs[0].From.Name)
	}
}

func TestMovement_JunctionLocationIsResolvedOnce(t *testing.T) {
	resolver := &b7CountingResolver{
		entries: []b7CountingResolverEntry{
			{"XXBBB", Coordinate{Longitude: -0.190278, Latitude: 51.148056}},
			{"XXAAA", Coordinate{Longitude: 1.0, Latitude: 51.0}},
		},
	}
	legs, err := ParseMovement("Pickup XXBBB to Port GBFXT Road\nPort GBFXT to Port XXAAA Road\nPort XXAAA to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.Resolver = resolver

	if _, err := DefaultEngine().CalculateMovement(req); err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if resolver.calls != 2 {
		t.Fatalf("XXBBB and XXAAA are each resolved once; GBFXT comes from the port database: calls = %d, want 2", resolver.calls)
	}
}

func TestMovement_SingleRoute_EndpointsSnappingToOneNode_ReturnsTwoPointLine(t *testing.T) {
	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("Ports failed: %v", err)
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("UnLocodes failed: %v", err)
	}
	melbournePort, err := ports.GetByCode("AUMEL")
	if err != nil || melbournePort == nil {
		t.Fatalf("GetByCode(AUMEL) failed: %v", err)
	}
	altona := *unLocodes.GetByCode("AUALT").Coordinate

	route, err := Calculate(melbournePort.Coordinate, altona, nil)
	if err != nil {
		t.Fatalf("Calculate failed: %v", err)
	}
	if got := len(route.Geometry.Positions()); got != 2 {
		t.Fatalf("positions len = %d, want 2", got)
	}
	if route.Properties.Length < 5.0 || route.Properties.Length > 60.0 {
		t.Fatalf("Length = %v, want [5, 60]", route.Properties.Length)
	}
}

func TestMovement_Coordinate_ToString_IsCultureInvariant(t *testing.T) {
	// Go's fmt formatting is inherently locale-invariant.
	got := Coordinate{Longitude: -0.19, Latitude: 51.1}.String()
	if got != "[-0.190000, 51.100000]" {
		t.Fatalf("String() = %q, want '[-0.190000, 51.100000]'", got)
	}
}

func TestMovement_AirLegs_AreStraightLinesWithNoLanePointsOrChokePoints(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Airport GBLHR Road\nAirport GBLHR to Airport AUMEL Air\nDelivery from airport AUMEL to place AUMRS Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	opts := NewOptions()
	opts.ReturnPassages = true
	req := NewMovementRequest(legs...)
	req.SeaOptions = opts

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}

	flight := result.Legs[1]
	if flight.Leg.Mode != ModeAir {
		t.Fatalf("flight.Leg.Mode = %v, want ModeAir", flight.Leg.Mode)
	}
	if got := len(flight.Feature.Geometry.Positions()); got != 2 {
		t.Fatalf("an air leg is one straight great-circle line: positions = %d, want 2", got)
	}
	if flight.Length() < 16500.0 || flight.Length() > 17300.0 {
		t.Fatalf("Heathrow to Melbourne great-circle distance: %v, want [16500, 17300]", flight.Length())
	}
	almostEqual(t, flight.DurationHours(), flight.Length()/800.0, 1e-6, "flight.DurationHours")
	if flight.Feature.Properties.TraversedPassages != nil && len(*flight.Feature.Properties.TraversedPassages) > 0 {
		t.Fatalf("TraversedPassages = %v, want nil or empty", *flight.Feature.Properties.TraversedPassages)
	}
	if _, ok := result.LengthByMode[ModeAir]; !ok {
		t.Fatalf("LengthByMode missing ModeAir")
	}
	if _, ok := result.LengthByMode[ModeRoad]; !ok {
		t.Fatalf("LengthByMode missing ModeRoad")
	}
}

func TestMovement_Emissions_UseGlecDefaultsPerModeAndAirDistanceBand(t *testing.T) {
	f := GlecDefaults()

	check := func(mode TransportMode, dist float64, svc AirCargoService, want float64) {
		t.Helper()
		got, err := f.GramsPerTonneKm(mode, dist, svc)
		if err != nil {
			t.Fatalf("GramsPerTonneKm(%v, %v, %v) failed: %v", mode, dist, svc, err)
		}
		if got != want {
			t.Fatalf("GramsPerTonneKm(%v, %v, %v) = %v, want %v", mode, dist, svc, got, want)
		}
	}

	check(ModeSea, 15000, AirServiceUnknown, 7.34)
	check(ModeRoad, 100, AirServiceUnknown, 125.0)
	check(ModeRail, 500, AirServiceUnknown, 30.7)
	check(ModeAir, 1499, AirServiceUnknown, 1413.0)
	check(ModeAir, 1500, AirServiceUnknown, 799.0)
	check(ModeAir, 1499, AirServiceFreighter, 1512.0)
	check(ModeAir, 9000, AirServiceFreighter, 638.0)
	check(ModeAir, 1499, AirServiceBelly, 1332.0)
	check(ModeAir, 9000, AirServiceBelly, 930.0)
	check(ModeRoad, 100, AirServiceFreighter, 125.0)
}

func TestMovement_Emissions_GlecDefaultsAreInternallyConsistent(t *testing.T) {
	sets := []struct {
		version string
		factors *EmissionFactors
	}{
		{"v3.3", GlecDefaults()},
		{"v3.2", GlecV32Defaults()},
	}

	for _, tc := range sets {
		t.Run(tc.version, func(t *testing.T) {
			f := tc.factors
			almostEqual(t, f.SeaGramsPerTonneKm, f.SeaGramsPerTeuKm/f.AverageTonnesPerTeu, 1e-9,
				fmt.Sprintf("GLEC %s per-tonne sea value is the per-TEU value at the average tonnes per TEU", tc.version))
			almostEqual(t, f.AirUnknownShortHaulGramsPerTonne,
				0.55*f.AirBellyShortHaulGramsPerTonne+0.45*f.AirFreighterShortHaulGramsPerTonne, 1.0,
				fmt.Sprintf("GLEC %s unknown short-haul air service", tc.version))
			almostEqual(t, f.AirUnknownLongHaulGramsPerTonne,
				0.55*f.AirBellyLongHaulGramsPerTonne+0.45*f.AirFreighterLongHaulGramsPerTonne, 1.0,
				fmt.Sprintf("GLEC %s unknown long-haul air service", tc.version))
		})
	}
}

func TestMovement_Emissions_GlecV32DefaultsDifferFromV33OnlyForSeaAndAir(t *testing.T) {
	v32 := GlecV32Defaults()
	v33 := GlecDefaults()

	if v32.SeaGramsPerTeuKm != 71.7 {
		t.Fatalf("v32.SeaGramsPerTeuKm = %v, want 71.7", v32.SeaGramsPerTeuKm)
	}
	if v32.SeaGramsPerTonneKm != 7.17 {
		t.Fatalf("v32.SeaGramsPerTonneKm = %v, want 7.17", v32.SeaGramsPerTonneKm)
	}
	checkAir := func(dist float64, svc AirCargoService, want float64) {
		t.Helper()
		got, err := v32.GramsPerTonneKm(ModeAir, dist, svc)
		if err != nil || got != want {
			t.Fatalf("v32 air(%v, %v) = %v (err=%v), want %v", dist, svc, got, err, want)
		}
	}
	checkAir(1499, AirServiceFreighter, 1516.0)
	checkAir(9000, AirServiceFreighter, 608.0)
	checkAir(1499, AirServiceBelly, 1239.0)
	checkAir(9000, AirServiceBelly, 936.0)
	checkAir(1499, AirServiceUnknown, 1363.0)
	checkAir(9000, AirServiceUnknown, 788.0)

	if v32.RoadGramsPerTonneKm != v33.RoadGramsPerTonneKm {
		t.Fatalf("RoadGramsPerTonneKm mismatch")
	}
	if v32.RailGramsPerTonneKm != v33.RailGramsPerTonneKm {
		t.Fatalf("RailGramsPerTonneKm mismatch")
	}
	if v32.RailNorthAmericaGramsPerTonneKm != v33.RailNorthAmericaGramsPerTonneKm {
		t.Fatalf("RailNorthAmericaGramsPerTonneKm mismatch")
	}
	if v32.AverageTonnesPerTeu != v33.AverageTonnesPerTeu {
		t.Fatalf("AverageTonnesPerTeu mismatch")
	}
	if v32.AirShortHaulMaxKm != v33.AirShortHaulMaxKm {
		t.Fatalf("AirShortHaulMaxKm mismatch")
	}
}

func TestMovement_Emissions_AirLegsAreChargedForTheirServiceOnTheGreatCircleDistance(t *testing.T) {
	fly := func(svc AirCargoService) *LegResult {
		t.Helper()
		req := NewMovementRequest(
			&MovementLeg{
				From:       b7MustLocCode(t, "GBLHR"),
				To:         b7MustLocCode(t, "AUMEL"),
				Mode:       ModeAir,
				AirService: svc,
			},
		)
		req.CargoTonnes = f64Ptr(2.0)
		res, err := DefaultEngine().CalculateMovement(req)
		if err != nil {
			t.Fatalf("CalculateMovement failed: %v", err)
		}
		return res.Legs[0]
	}

	freighter := fly(AirServiceFreighter)
	belly := fly(AirServiceBelly)
	unknown := fly(AirServiceUnknown)

	if *freighter.Feature.Properties.Co2eGramsPerTonneKm != 638.0 {
		t.Fatalf("freighter Co2eGramsPerTonneKm = %v, want 638.0", *freighter.Feature.Properties.Co2eGramsPerTonneKm)
	}
	almostEqual(t, *freighter.Feature.Properties.Co2eKg, 638.0*2.0*freighter.Length()/1000.0, 1e-6,
		"the GLEC air factors already include the +95 km adjustment, so no distance is added")
	if *freighter.Feature.Properties.AirService != "freighter" {
		t.Fatalf("freighter AirService = %q, want freighter", *freighter.Feature.Properties.AirService)
	}
	if *belly.Feature.Properties.Co2eGramsPerTonneKm != 930.0 {
		t.Fatalf("belly Co2eGramsPerTonneKm = %v, want 930.0", *belly.Feature.Properties.Co2eGramsPerTonneKm)
	}
	if *unknown.Feature.Properties.AirService != "unknown" {
		t.Fatalf("unknown AirService = %q, want unknown", *unknown.Feature.Properties.AirService)
	}
}

func TestMovement_Emissions_PerLegAndTotals_FollowIntensityTimesDistance(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, f64Ptr(20.0), nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	road := result.Legs[0]
	if road.Co2eGramsPerTonneKm() != 125.0 {
		t.Fatalf("road Co2eGramsPerTonneKm = %v, want 125.0", road.Co2eGramsPerTonneKm())
	}
	almostEqual(t, road.Co2eKgPerTonne(), 125.0*road.Length()/1000.0, 1e-9, "road Co2eKgPerTonne")
	almostEqual(t, *road.Co2eKg(), road.Co2eKgPerTonne()*20.0, 1e-9, "road Co2eKg")

	sea := result.Legs[1]
	if sea.Co2eGramsPerTonneKm() != 7.34 {
		t.Fatalf("sea Co2eGramsPerTonneKm = %v, want 7.34", sea.Co2eGramsPerTonneKm())
	}
	almostEqual(t, sea.Co2eKgPerTonne(), 7.34*sea.Length()/1000.0, 1e-9, "sea Co2eKgPerTonne")

	if *result.CargoTonnes != 20.0 {
		t.Fatalf("CargoTonnes = %v, want 20.0", *result.CargoTonnes)
	}
	var sumPerTonne float64
	for _, l := range result.Legs {
		sumPerTonne += l.Co2eKgPerTonne()
	}
	almostEqual(t, result.TotalCo2eKgPerTonne, sumPerTonne, 1e-9, "TotalCo2eKgPerTonne")
	almostEqual(t, *result.TotalCo2eKg, result.TotalCo2eKgPerTonne*20.0, 1e-9, "TotalCo2eKg")
}

func TestMovement_Emissions_WithoutCargoWeight_ReportOnlyPerTonneFigures(t *testing.T) {
	result, err := CalculateMovementText("Port GBFXT to Port SGSIN Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	if result.CargoTonnes != nil {
		t.Fatalf("CargoTonnes = %v, want nil", result.CargoTonnes)
	}
	if result.TotalCo2eKg != nil {
		t.Fatalf("TotalCo2eKg = %v, want nil", result.TotalCo2eKg)
	}
	if result.Legs[0].Co2eKg() != nil {
		t.Fatalf("Legs[0].Co2eKg = %v, want nil", result.Legs[0].Co2eKg())
	}
	if result.Legs[0].Co2eKgPerTonne() <= 100.0 {
		t.Fatalf("Co2eKgPerTonne = %v, want > 100.0", result.Legs[0].Co2eKgPerTonne())
	}

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var doc struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	props := doc.Features[0].Properties
	if props["co2e_g_per_tonne_km"].(float64) != 7.34 {
		t.Fatalf("co2e_g_per_tonne_km = %v, want 7.34", props["co2e_g_per_tonne_km"])
	}
	if _, exists := props["co2e_kg"]; exists {
		t.Fatalf("co2e_kg should not exist in JSON")
	}
	if doc.Properties["total_co2e_kg_per_tonne"].(float64) <= 100.0 {
		t.Fatalf("total_co2e_kg_per_tonne = %v, want > 100.0", doc.Properties["total_co2e_kg_per_tonne"])
	}
}

func TestMovement_Emissions_ConvertLengthToKilometresWhenUnitsDiffer(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	opts := NewOptions()
	opts.Units = UnitNauticalMiles
	req.SeaOptions = opts

	inNaut, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	inKm, err := CalculateMovementText("Port GBFXT to Port SGSIN Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	almostEqual(t, inNaut.Legs[0].Co2eKgPerTonne(), inKm.Legs[0].Co2eKgPerTonne(), 1e-6, "Co2eKgPerTonne unit independence")
}

func TestMovement_Emissions_CustomFactorsAreHonoured(t *testing.T) {
	legs, err := ParseMovement("Pickup GBLGW to Port GBFXT Road")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	custom := GlecDefaults()
	custom.RoadGramsPerTonneKm = 50.0
	req.Emissions = custom

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if result.Legs[0].Co2eGramsPerTonneKm() != 50.0 {
		t.Fatalf("Co2eGramsPerTonneKm = %v, want 50.0", result.Legs[0].Co2eGramsPerTonneKm())
	}
}

func TestMovement_Emissions_SeaLegsUsePerTeuRateWhenTeuIsGiven(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, f64Ptr(12.0), f64Ptr(2.0))
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	sea := result.Legs[1]
	if sea.Co2eBasis() != "teu" {
		t.Fatalf("sea.Co2eBasis() = %q, want teu", sea.Co2eBasis())
	}
	if *sea.Co2eGramsPerTeuKm() != 73.4 {
		t.Fatalf("sea.Co2eGramsPerTeuKm = %v, want 73.4", *sea.Co2eGramsPerTeuKm())
	}
	almostEqual(t, *sea.Co2eKg(), 73.4*2.0*sea.Length()/1000.0, 1e-9, "sea.Co2eKg")

	road := result.Legs[0]
	if road.Co2eBasis() != "teu_average_weight" {
		t.Fatalf("road.Co2eBasis() = %q, want teu_average_weight", road.Co2eBasis())
	}
	almostEqual(t, *road.Co2eKg(), road.Co2eKgPerTonne()*20.0, 1e-9, "road.Co2eKg")
	almostEqual(t, *road.Co2eGramsPerTeuKm(), 1250.0, 1e-9, "125 g per tonne-km at 10 t per TEU")

	if *result.CargoTeu != 2.0 {
		t.Fatalf("CargoTeu = %v, want 2.0", *result.CargoTeu)
	}
	var sumCo2 float64
	for _, l := range result.Legs {
		sumCo2 += *l.Co2eKg()
	}
	almostEqual(t, *result.TotalCo2eKg, sumCo2, 1e-9, "TotalCo2eKg")

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var doc struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	seaProps := doc.Features[1].Properties
	if seaProps["co2e_basis"] != "teu" {
		t.Fatalf("seaProps.co2e_basis = %v, want teu", seaProps["co2e_basis"])
	}
	if seaProps["co2e_g_per_teu_km"].(float64) != 73.4 {
		t.Fatalf("seaProps.co2e_g_per_teu_km = %v, want 73.4", seaProps["co2e_g_per_teu_km"])
	}
	if doc.Properties["cargo_teu"].(float64) != 2.0 {
		t.Fatalf("properties.cargo_teu = %v, want 2.0", doc.Properties["cargo_teu"])
	}
	roadProps := doc.Features[0].Properties
	almostEqual(t, roadProps["co2e_g_per_teu_km"].(float64), 1250.0, 1e-9, "roadProps.co2e_g_per_teu_km")
}

func TestMovement_Emissions_EveryContainerisedLeg_IsItsPerTeuRateTimesTeuTimesKm(t *testing.T) {
	cases := []struct {
		name   string
		tonnes *float64
		teu    float64
	}{
		{"12t_1teu", f64Ptr(12.0), 1.0},
		{"nil_1teu", nil, 1.0},
		{"3t_1teu", f64Ptr(3.0), 1.0},
		{"30t_2teu", f64Ptr(30.0), 2.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, tc.tonnes, f64Ptr(tc.teu))
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}
			for _, leg := range result.Legs {
				rate := leg.Co2eGramsPerTeuKm()
				if rate == nil {
					t.Fatalf("leg %d (%s) is charged per container", leg.Sequence, leg.Leg.Mode)
				}
				almostEqual(t, *leg.Co2eKg(), *rate*tc.teu*leg.Length()/1000.0, 1e-9, fmt.Sprintf("leg %d Co2eKg", leg.Sequence))
			}
		})
	}
}

func TestMovement_Emissions_LightFclContainers_ChargeRoadLegsPerContainer(t *testing.T) {
	// 100 kg in 2 TEU: each container still needs a whole truck, so the road legs are charged at 10 t per TEU.
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, f64Ptr(0.1), f64Ptr(2.0))
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	var sumCo2 float64
	for _, leg := range result.Legs {
		sumCo2 += *leg.Co2eKg()
		if leg.Leg.Mode == ModeRoad {
			if leg.Co2eBasis() != "teu_average_weight" {
				t.Fatalf("road Co2eBasis = %q, want teu_average_weight", leg.Co2eBasis())
			}
			almostEqual(t, *leg.Co2eKg(), leg.Co2eKgPerTonne()*20.0, 1e-9, "road Co2eKg via per-tonne")
			almostEqual(t, *leg.Co2eKg(), 125.0*20.0*leg.Length()/1000.0, 1e-9, "GLEC road 125 g/t-km over 20 t, length in km")
		}
		if leg.Leg.Mode == ModeSea && leg.Co2eBasis() != "teu" {
			t.Fatalf("sea Co2eBasis = %q, want teu", leg.Co2eBasis())
		}
	}
	almostEqual(t, *result.TotalCo2eKg, sumCo2, 1e-9, "TotalCo2eKg")
}

func TestMovement_Emissions_FclRoadLegs_UseTheGreaterOfStatedWeightAndTeuAverage(t *testing.T) {
	cases := []struct {
		name          string
		tonnes        float64
		basis         string
		chargedTonnes float64
		gramsPerTeuKm float64
	}{
		{"heavier_than_average", 30.0, "tonnes", 30.0, 1875.0},
		{"exactly_average", 20.0, "tonnes", 20.0, 1250.0},
		{"below_average", 19.9, "teu_average_weight", 20.0, 1250.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, f64Ptr(tc.tonnes), f64Ptr(2.0))
			if err != nil {
				t.Fatalf("CalculateMovementText failed: %v", err)
			}

			road := result.Legs[0]
			if road.Co2eBasis() != tc.basis {
				t.Fatalf("road.Co2eBasis() = %q, want %q", road.Co2eBasis(), tc.basis)
			}
			almostEqual(t, *road.Co2eKg(), road.Co2eKgPerTonne()*tc.chargedTonnes, 1e-9, "road.Co2eKg")
			almostEqual(t, *road.Co2eGramsPerTeuKm(), tc.gramsPerTeuKm, 1e-9, "125 g per tonne-km times the tonnes charged per TEU")
		})
	}
}

func TestMovement_Emissions_FclRailLegs_ArePerContainerButAirLegsKeepTheStatedWeight(t *testing.T) {
	railReq := NewMovementRequest(
		&MovementLeg{
			From: LocationFromCoordinate(b7ExtraPlaces["GBLON"], "London"),
			To:   LocationFromCoordinate(Coordinate{Longitude: 1.3108, Latitude: 51.9630}, "Felixstowe"),
			Mode: ModeRail,
			Kind: LegPickup,
		},
	)
	railReq.CargoTonnes = f64Ptr(0.5)
	railReq.CargoTeu = f64Ptr(1.0)

	railRes, err := DefaultEngine().CalculateMovement(railReq)
	if err != nil {
		t.Fatalf("rail CalculateMovement failed: %v", err)
	}
	rail := railRes.Legs[0]
	if rail.Co2eBasis() != "teu_average_weight" {
		t.Fatalf("rail Co2eBasis = %q, want teu_average_weight", rail.Co2eBasis())
	}
	almostEqual(t, *rail.Co2eKg(), rail.Co2eKgPerTonne()*10.0, 1e-9, "rail Co2eKg")
	almostEqual(t, *rail.Co2eGramsPerTeuKm(), rail.Co2eGramsPerTonneKm()*10.0, 1e-9, "rail Co2eGramsPerTeuKm")

	railReq.CargoTonnes = f64Ptr(15.0)
	heavyRailRes, err := DefaultEngine().CalculateMovement(railReq)
	if err != nil {
		t.Fatalf("heavy rail CalculateMovement failed: %v", err)
	}
	heavyRail := heavyRailRes.Legs[0]
	if heavyRail.Co2eBasis() != "tonnes" {
		t.Fatalf("15 t is above the 10 t average for one TEU: Co2eBasis = %q", heavyRail.Co2eBasis())
	}
	almostEqual(t, *heavyRail.Co2eGramsPerTeuKm(), heavyRail.Co2eGramsPerTonneKm()*15.0, 1e-9, "heavyRail Co2eGramsPerTeuKm")

	airRes, err := CalculateMovementText("Airport GBLHR to Airport AUMEL Air", nil, nil, nil, f64Ptr(0.5), f64Ptr(1.0))
	if err != nil {
		t.Fatalf("air CalculateMovementText failed: %v", err)
	}
	air := airRes.Legs[0]
	if air.Co2eBasis() != "tonnes" {
		t.Fatalf("air cargo is not carried in TEU slots: Co2eBasis = %q", air.Co2eBasis())
	}
	almostEqual(t, *air.Co2eKg(), air.Co2eKgPerTonne()*0.5, 1e-9, "air Co2eKg")
	if air.Co2eGramsPerTeuKm() != nil {
		t.Fatalf("air legs are not charged per container: Co2eGramsPerTeuKm = %v", *air.Co2eGramsPerTeuKm())
	}
}

func TestMovement_Emissions_WeightOnly_IsUnchangedOnEveryLeg(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, f64Ptr(0.1), nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	for _, leg := range result.Legs {
		if leg.Co2eBasis() != "tonnes" {
			t.Fatalf("leg %d Co2eBasis = %q, want tonnes", leg.Sequence, leg.Co2eBasis())
		}
		if math.Abs(*leg.Co2eKg()-leg.Co2eKgPerTonne()*0.1) >= 1e-9 {
			t.Fatalf("leg %d Co2eKg = %v, want %v", leg.Sequence, *leg.Co2eKg(), leg.Co2eKgPerTonne()*0.1)
		}
		if leg.Co2eGramsPerTeuKm() != nil {
			t.Fatalf("no TEU count was given: leg %d Co2eGramsPerTeuKm = %v", leg.Sequence, *leg.Co2eGramsPerTeuKm())
		}
	}
}

func TestMovement_Emissions_TeuOnly_InfersAverageWeightForNonSeaLegs(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, nil, f64Ptr(1.0))
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	road := result.Legs[0]
	if road.Co2eBasis() != "teu_average_weight" {
		t.Fatalf("road.Co2eBasis() = %q, want teu_average_weight", road.Co2eBasis())
	}
	almostEqual(t, *road.Co2eKg(), road.Co2eKgPerTonne()*10.0, 1e-9, "GLEC average of 10 t per TEU")
	if result.Legs[1].Co2eBasis() != "teu" {
		t.Fatalf("Legs[1].Co2eBasis() = %q, want teu", result.Legs[1].Co2eBasis())
	}
	if result.CargoTonnes != nil {
		t.Fatalf("CargoTonnes = %v, want nil", result.CargoTonnes)
	}
	if result.TotalCo2eKg == nil {
		t.Fatalf("TotalCo2eKg should not be nil")
	}
}

func TestMovement_Time_DefaultModelIncludesExplicitSeaAndConnectionAllowances(t *testing.T) {
	result, err := CalculateMovementText(b7MelbourneMovement, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementText failed: %v", err)
	}

	road := result.Legs[0]
	if road.PortHours() != 0.0 {
		t.Fatalf("road.PortHours() = %v, want 0.0", road.PortHours())
	}
	if road.TransitHours() != road.DurationHours() {
		t.Fatalf("road.TransitHours() = %v, want %v", road.TransitHours(), road.DurationHours())
	}

	sea := result.Legs[1]
	if sea.PortHours() != 48.0 {
		t.Fatalf("24 h at each end of a sea leg: sea.PortHours() = %v, want 48.0", sea.PortHours())
	}
	almostEqual(t, sea.DurationHours(), sea.Length()/(16.0*1.852), 1e-6, "steaming at 16 knots")
	if sea.Feature.Properties.OperationalAllowanceCorridor == nil || *sea.Feature.Properties.OperationalAllowanceCorridor != "asia-north-europe" {
		t.Fatalf("OperationalAllowanceCorridor = %v, want asia-north-europe", sea.Feature.Properties.OperationalAllowanceCorridor)
	}
	almostEqual(t, sea.OperationalAllowanceHours(), sea.DurationHours()*0.63, 1e-9, "sea OperationalAllowanceHours")
	if sea.ConnectionHours() != 0.0 {
		t.Fatalf("the first sea leg has no preceding service to connect from: ConnectionHours = %v", sea.ConnectionHours())
	}
	almostEqual(t, sea.TransitHours(), sea.DurationHours()*1.63+48.0, 1e-9, "sea TransitHours")

	connectingSea := result.Legs[2]
	if connectingSea.ConnectionHours() != 48.0 {
		t.Fatalf("consecutive sea legs are modelled as a transshipment: ConnectionHours = %v", connectingSea.ConnectionHours())
	}

	if result.TotalPortHours != 2*48.0 {
		t.Fatalf("TotalPortHours = %v, want 96.0", result.TotalPortHours)
	}
	if connectingSea.Feature.Properties.OperationalAllowanceCorridor == nil || *connectingSea.Feature.Properties.OperationalAllowanceCorridor != "default" {
		t.Fatalf("Singapore to Melbourne has no fitted corridor: got %v", connectingSea.Feature.Properties.OperationalAllowanceCorridor)
	}
	almostEqual(t, result.TotalOperationalAllowanceHours, sea.DurationHours()*0.63+connectingSea.DurationHours()*0.20, 1e-9, "TotalOperationalAllowanceHours")
	if result.TotalConnectionHours != 48.0 {
		t.Fatalf("TotalConnectionHours = %v, want 48.0", result.TotalConnectionHours)
	}
	almostEqual(t, result.TotalTransitHours,
		result.TotalDurationHours+result.TotalOperationalAllowanceHours+result.TotalPortHours+result.TotalConnectionHours,
		1e-9, "TotalTransitHours")
	days := result.TotalTransitHours / 24.0
	if days < 53.0 || days > 56.0 {
		t.Fatalf("the corridor allowances put the UK–Melbourne movement inside 53..56 days: got %v", days)
	}

	rawJSON, err := result.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON failed: %v", err)
	}
	var doc struct {
		Features []struct {
			Properties map[string]any `json:"properties"`
		} `json:"features"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	seaProps := doc.Features[1].Properties
	if seaProps["port_hours"].(float64) != 48.0 {
		t.Fatalf("seaProps.port_hours = %v, want 48.0", seaProps["port_hours"])
	}
	almostEqual(t, seaProps["operational_allowance_hours"].(float64), sea.OperationalAllowanceHours(), 1e-9, "seaProps.operational_allowance_hours")
	if seaProps["connection_hours"].(float64) != 0.0 {
		t.Fatalf("seaProps.connection_hours = %v, want 0.0", seaProps["connection_hours"])
	}
	totals := doc.Properties
	almostEqual(t, totals["total_operational_allowance_hours"].(float64), result.TotalOperationalAllowanceHours, 1e-9, "totals.total_operational_allowance_hours")
	if totals["total_connection_hours"].(float64) != 48.0 {
		t.Fatalf("totals.total_connection_hours = %v, want 48.0", totals["total_connection_hours"])
	}
	almostEqual(t, totals["total_transit_hours"].(float64), result.TotalTransitHours, 1e-9, "totals.total_transit_hours")
}

func TestMovement_Time_AllAllowancesCanBeSwitchedOffForPureTravelTime(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.PortDwellHours = 0.0
	req.SeaOperationalAllowance = f64Ptr(0.0)
	req.TransshipmentConnectionHours = 0.0

	result, err := DefaultEngine().CalculateMovement(req)
	if err != nil {
		t.Fatalf("CalculateMovement failed: %v", err)
	}
	if result.Legs[0].PortHours() != 0.0 {
		t.Fatalf("PortHours = %v, want 0.0", result.Legs[0].PortHours())
	}
	if result.TotalTransitHours != result.TotalDurationHours {
		t.Fatalf("TotalTransitHours = %v, want %v", result.TotalTransitHours, result.TotalDurationHours)
	}
}

func TestMovement_Time_InvalidOperationalAllowanceIsRejected(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.SeaOperationalAllowance = f64Ptr(math.NaN())

	_, err = DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrOutOfRange, "operational allowance")
}

func TestMovement_Time_InvalidConnectionTimeIsRejected(t *testing.T) {
	legs, err := ParseMovement("Port GBFXT to Port SGSIN Sea")
	if err != nil {
		t.Fatalf("ParseMovement failed: %v", err)
	}
	req := NewMovementRequest(legs...)
	req.TransshipmentConnectionHours = -1.0

	_, err = DefaultEngine().CalculateMovement(req)
	assertErrIs(t, err, ErrOutOfRange, "connection time")
}

func TestMovement_Locate_ResolvesCodesFromPortsThenUnLocode(t *testing.T) {
	paris, err := Locate("FRPAR")
	if err != nil {
		t.Fatalf("Locate(FRPAR) failed: %v", err)
	}
	if paris.Source != "unlocode" {
		t.Fatalf("Paris is not a sea port: Source = %q", paris.Source)
	}
	almostEqual(t, paris.Coordinate.Latitude, 48.85, 0.01, "Paris lat")

	london, err := Locate("gblon")
	if err != nil {
		t.Fatalf("Locate(gblon) failed: %v", err)
	}
	if london.Source != "ports" || london.Port == nil || london.Port.Name != "London" {
		t.Fatalf("unexpected london: %+v", london)
	}

	jebelAli, err := Locate("AEJEA")
	if err != nil {
		t.Fatalf("Locate(AEJEA) failed: %v", err)
	}
	if jebelAli.Source != "ports" {
		t.Fatalf("UN/LOCODE has no coordinates for Jebel Ali: Source = %q", jebelAli.Source)
	}

	_, err = Locate("XXZZZ")
	assertErrIs(t, err, ErrInvalidArgument, "XXZZZ")
}
