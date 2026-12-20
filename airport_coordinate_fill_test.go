package traderouter

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

const b4AirportFillMarker = "Airport fill, "

type b4AirportFillRow struct {
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
	Source string  `json:"source"`
}

type b4AirportFillPublishedRow struct {
	Code      string
	Name      string
	HasLon    bool
	HasLat    bool
	Functions LocationFunctions
}

func b4AirportFillLoadRows(t *testing.T) []b4AirportFillRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode-supplement.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode-supplement.json.gz) failed: %v", err)
	}
	var all []b4AirportFillRow
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatalf("failed to parse unlocode-supplement.json.gz: %v", err)
	}
	rows := make([]b4AirportFillRow, 0, len(all))
	for _, row := range all {
		if strings.HasPrefix(row.Source, b4AirportFillMarker) {
			rows = append(rows, row)
		}
	}
	return rows
}

func b4AirportFillLoadPublishedRows(t *testing.T) map[string]b4AirportFillPublishedRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode.json.gz) failed: %v", err)
	}
	result := make(map[string]b4AirportFillPublishedRow, 120_000)
	s := jsonScan{b: data}
	if err := s.expect('['); err != nil {
		t.Fatalf("unlocode.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == ']' {
			break
		}
		if err := s.expect('['); err != nil {
			t.Fatalf("unlocode.json.gz row: %v", err)
		}
		code, err := s.readString()
		if err != nil {
			t.Fatalf("unlocode.json.gz code: %v", err)
		}
		if err := s.expect(','); err != nil {
			t.Fatalf("unlocode.json.gz: %v", err)
		}
		name, err := s.readNullableString()
		if err != nil {
			t.Fatalf("unlocode.json.gz name: %v", err)
		}
		if err := s.expect(','); err != nil {
			t.Fatalf("unlocode.json.gz: %v", err)
		}
		_, hasLon, err := s.readNullableFloat64()
		if err != nil {
			t.Fatalf("unlocode.json.gz lon: %v", err)
		}
		if err := s.expect(','); err != nil {
			t.Fatalf("unlocode.json.gz: %v", err)
		}
		_, hasLat, err := s.readNullableFloat64()
		if err != nil {
			t.Fatalf("unlocode.json.gz lat: %v", err)
		}
		if err := s.expect(','); err != nil {
			t.Fatalf("unlocode.json.gz: %v", err)
		}
		fnInt, err := s.readInt()
		if err != nil {
			t.Fatalf("unlocode.json.gz functions: %v", err)
		}
		if err := s.expect(']'); err != nil {
			t.Fatalf("unlocode.json.gz: %v", err)
		}
		result[code] = b4AirportFillPublishedRow{
			Code:      code,
			Name:      name,
			HasLon:    hasLon,
			HasLat:    hasLat,
			Functions: LocationFunctions(fnInt),
		}
		s.skipComma()
	}
	return result
}

func TestAirportCoordinateFill_Rows_FillOnlyAirportsThatUneceLeavesWithoutAPosition(t *testing.T) {
	rows := b4AirportFillLoadRows(t)
	published := b4AirportFillLoadPublishedRows(t)

	if len(rows) != 1_143 {
		t.Fatalf("len(rows) = %d, want 1143", len(rows))
	}
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if _, dup := seen[row.Code]; dup {
			t.Fatalf("duplicate airport fill code %q", row.Code)
		}
		seen[row.Code] = struct{}{}

		original, ok := published[row.Code]
		if !ok {
			t.Fatalf("%s not found in published unlocode.json.gz", row.Code)
		}
		if original.HasLon {
			t.Fatalf("%s is filled only because UNECE publishes no coordinate", row.Code)
		}
		if original.Functions&FuncAirport != FuncAirport {
			t.Fatalf("%s must be an airport, got functions %v", row.Code, original.Functions)
		}
		if row.Name != original.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", row.Code, row.Name, original.Name)
		}
		pattern := `^Airport fill, OurAirports \S+ .+, IATA ` + regexp.QuoteMeta(row.Code[2:]) + `$`
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Fatalf("failed to compile regex %q: %v", pattern, err)
		}
		if !re.MatchString(row.Source) {
			t.Fatalf("%s must cite the airport carrying its IATA code, got %q", row.Code, row.Source)
		}
	}
}

func TestAirportCoordinateFill_Locate_PlacesMajorAirportsByCode(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"JPNRT", 140.39, 35.77}, // Narita.
		{"USDFW", -97.04, 32.90}, // Dallas-Fort Worth.
		{"CNPEK", 116.58, 40.08}, // Beijing Capital, filed by UN/LOCODE as Beijing Shoudu International Apt.
		{"CAYUL", -73.74, 45.47}, // Montreal-Dorval, now Pierre Elliott Trudeau.
		{"SEARN", 17.92, 59.65},  // Arlanda.
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "unlocode" {
				t.Fatalf("resolved.Source = %q, want unlocode", resolved.Source)
			}
			rec := unLocodes.GetByCode(tc.code)
			if rec == nil || !strings.HasPrefix(rec.CoordinateSource, b4AirportFillMarker) {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, rec.CoordinateSource, b4AirportFillMarker)
			}
			distKm, err := DistanceKm(resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if !(distKm < 5.0) {
				t.Fatalf("distance for %s = %v km, want < 5.0 km", tc.code, distKm)
			}
		})
	}
}

func TestAirportCoordinateFill_Locate_PlacesLatrobeInPennsylvaniaNotAtThePortListsLagunaBeach(t *testing.T) {
	resolved, err := Locate("USLBE")
	if err != nil {
		t.Fatalf("Locate(USLBE) failed: %v", err)
	}
	if resolved.Source != "unlocode" {
		t.Fatalf("resolved.Source = %q, want unlocode", resolved.Source)
	}
	if resolved.Port != nil {
		t.Fatalf("resolved.Port = %+v, want nil", resolved.Port)
	}
	distKm, err := DistanceKm(resolved.Coordinate, Coordinate{Longitude: -79.40, Latitude: 40.28})
	if err != nil {
		t.Fatalf("DistanceKm failed: %v", err)
	}
	if !(distKm < 5.0) {
		t.Fatalf("distance for USLBE = %v km, want < 5.0 km", distKm)
	}
}

func TestAirportCoordinateFill_Movement_AirLegBetweenFilledAirportsUsesGreatCircleDistance(t *testing.T) {
	plan := PlanFrom(AirportWaypoint("JPNRT")).
		ThenTo(AirportWaypoint("USDFW"), ModeAir)

	res, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}
	if len(res.Legs) != 1 {
		t.Fatalf("len(Legs) = %d, want 1", len(res.Legs))
	}
	leg := res.Legs[0]
	if leg.Feature.Properties.DistanceBasis == nil || *leg.Feature.Properties.DistanceBasis != "great_circle" {
		t.Fatalf("DistanceBasis = %v, want great_circle", leg.Feature.Properties.DistanceBasis)
	}
	if leg.Length() < 10_000.0 || leg.Length() > 10_400.0 {
		t.Fatalf("leg.Length() = %v, want in [10000.0, 10400.0]", leg.Length())
	}
}
