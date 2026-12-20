package traderouter

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// Supplement rows written by tools/fill-added-unlocode-coordinates.py, and the hand-reviewed rows added with them.

const b4AddedFillMarker = "Added fill, "

type b4AddedFillRow struct {
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
	Source string  `json:"source"`
}

type b4AddedFillPublishedRow struct {
	Code      string
	Name      string
	HasLon    bool
	HasLat    bool
	Functions LocationFunctions
}

func b4AddedFillLoadSupplement(t *testing.T) []b4AddedFillRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode-supplement.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode-supplement.json.gz) failed: %v", err)
	}
	var all []b4AddedFillRow
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatalf("failed to parse unlocode-supplement.json.gz: %v", err)
	}
	return all
}

func b4AddedFillLoadPublishedRows(t *testing.T) map[string]b4AddedFillPublishedRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode.json.gz) failed: %v", err)
	}
	result := make(map[string]b4AddedFillPublishedRow, 120_000)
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
		result[code] = b4AddedFillPublishedRow{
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

func TestAddedCoordinateFill_Rows_FillOnlyCodesNoOtherSourcePlacesAndLeavePortListCodesAlone(t *testing.T) {
	supplement := b4AddedFillLoadSupplement(t)
	published := b4AddedFillLoadPublishedRows(t)
	aliases, err := LoadPortCodeAliases()
	if err != nil {
		t.Fatalf("LoadPortCodeAliases failed: %v", err)
	}
	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}

	aliasValues := make(map[string]struct{}, len(aliases))
	for _, v := range aliases {
		aliasValues[v] = struct{}{}
	}

	seenAll := make(map[string]struct{}, len(supplement))
	rows := make([]b4AddedFillRow, 0, 1_500)
	for _, item := range supplement {
		if _, dup := seenAll[item.Code]; dup {
			t.Fatalf("duplicate supplement code %q", item.Code)
		}
		seenAll[item.Code] = struct{}{}
		if strings.HasPrefix(item.Source, b4AddedFillMarker) {
			rows = append(rows, item)
		}
	}

	if len(rows) != 1_484 { // 1,485 generated; a reviewed row replaced the Port of Palm Beach (USPBC).
		t.Fatalf("len(rows) = %d, want 1484", len(rows))
	}

	sourceRe := regexp.MustCompile(`^Added fill, (GeoNames .+, geonameId \d+|Wikidata Q\d+ .+; GeoNames .+, geonameId \d+, [\d.]+ km away|OurAirports \S+ .+, IATA [A-Z0-9]{3})`)
	for _, row := range rows {
		original, ok := published[row.Code]
		if !ok {
			t.Fatalf("%s not found in published unlocode.json.gz", row.Code)
		}
		if original.HasLon {
			t.Fatalf("%s is filled only because UNECE publishes no coordinate", row.Code)
		}
		if row.Name != original.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", row.Code, row.Name, original.Name)
		}
		candidates, err := ports.GetByCodeCandidates(row.Code)
		if err != nil {
			t.Fatalf("GetByCodeCandidates(%s) failed: %v", row.Code, err)
		}
		if len(candidates) != 0 {
			t.Fatalf("the fill leaves the port list's %s alone, got %d candidates", row.Code, len(candidates))
		}
		if _, ok := aliases[row.Code]; ok {
			t.Fatalf("aliases keys must not contain %s", row.Code)
		}
		if _, ok := aliasValues[row.Code]; ok {
			t.Fatalf("aliases values must not contain %s", row.Code)
		}
		if !sourceRe.MatchString(row.Source) {
			t.Fatalf("%s source %q did not match expected pattern", row.Code, row.Source)
		}
	}
}

func TestAddedCoordinateFill_Locate_PlacesFilledCodes(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"USSXU", -148.89, 61.71}, // Sutton, Alaska: linked by GeoNames, confirmed in its subdivision.
		{"USWCA", -84.25, 39.67},  // West Carrollton, Ohio.
		{"ITSBM", 11.09, 44.77},   // Solara di Bomporto, Modena.
		{"USLCG", -92.40, 31.09},  // Le Compte, Louisiana: the only Lecompte in the country, confirmed in its subdivision.
		{"GBSYN", 0.78, 51.53},    // Shoeburyness, Essex.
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
			if rec == nil || !strings.HasPrefix(rec.CoordinateSource, b4AddedFillMarker) {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, rec.CoordinateSource, b4AddedFillMarker)
			}
			distKm, err := DistanceKm(resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if !(distKm < 2.0) {
				t.Fatalf("distance for %s = %v km, want < 2.0 km", tc.code, distKm)
			}
		})
	}
}

func TestAddedCoordinateFill_Locate_PlacesHandReviewedCodes(t *testing.T) {
	cases := []struct {
		code   string
		source string
		lon    float64
		lat    float64
	}{
		{"ILTAB", "Wikipedia, Taba Border Crossing", 34.90, 29.49},
		{"GBDNG", "GeoNames, Donnington, geonameId 13269858", -2.44, 52.72},
		{"CNYCG", "GeoNames, Yichang, geonameId 1786764", 111.28, 30.71},
		{"CZPRB", "GeoNames, Pardubice, geonameId 3068582", 15.78, 50.04},
		{"USILC", "GeoNames, Charleston, geonameId 4235668", -88.18, 39.50}, // Replaces a generated row at St. Charles, Illinois.
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			record := unLocodes.GetByCode(tc.code)
			if record == nil {
				t.Fatalf("%s missing from UnLocodes", tc.code)
			}
			if !strings.HasPrefix(record.CoordinateSource, tc.source) {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, record.CoordinateSource, tc.source)
			}
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			distKm, err := DistanceKm(resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if !(distKm < 2.0) {
				t.Fatalf("distance for %s = %v km, want < 2.0 km", tc.code, distKm)
			}
		})
	}
}

// Reviewed on 18 November 2026: codes UNECE publishes without a position that no generated row could place.
func TestAddedCoordinateFill_Locate_PlacesCodesReviewedOn18November(t *testing.T) {
	cases := []struct {
		code   string
		source string
		lon    float64
		lat    float64
	}{
		{"USKCK", "GeoNames, Kansas City, geonameId 4273837", -94.63, 39.11}, // Kansas, not the Missouri airport.
		{"IDAJN", "ShipNext, Ardjuna Marine Terminal", 107.74, -5.90},        // Offshore, not the inland village.
		{"TRKCO", "OurAirports LTBQ Cengiz Topel Airport", 30.08, 40.74},
		{"CNQSE", "GeoNames, Qingshuihe, geonameId 13293570", 114.09, 22.57},
		{"CNFRT", "GeoNames, Foshan New Port, geonameId 11524246", 113.13, 22.98},
		{"GBLUT", "GeoNames, Luton, geonameId 2643339", -0.42, 51.88},
		{"PHCVE", "GeoNames, Cavite City, geonameId 1717641", 120.90, 14.48}, // On Manila Bay.
		{"GBPFT", "GeoNames, Purfleet-on-Thames, geonameId 2639845", 0.24, 51.48},
		{"CAYTO", "GeoNames, Metropolitan Area Apt, geonameId 11549704", -79.40, 43.72},
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			record := unLocodes.GetByCode(tc.code)
			if record == nil {
				t.Fatalf("%s missing from UnLocodes", tc.code)
			}
			if !strings.HasPrefix(record.CoordinateSource, tc.source) {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, record.CoordinateSource, tc.source)
			}
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			distKm, err := DistanceKm(resolved.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if !(distKm < 2.0) {
				t.Fatalf("distance for %s = %v km, want < 2.0 km", tc.code, distKm)
			}
		})
	}
}
