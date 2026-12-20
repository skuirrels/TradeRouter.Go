package traderouter

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

const b4PortFillMarker = "Port fill, "

type b4PortFillRow struct {
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
	Source string  `json:"source"`
}

type b4PortFillPublishedRow struct {
	Code      string
	Name      string
	HasLon    bool
	HasLat    bool
	Functions LocationFunctions
}

func b4PortFillLoadRows(t *testing.T) []b4PortFillRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode-supplement.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode-supplement.json.gz) failed: %v", err)
	}
	var all []b4PortFillRow
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatalf("failed to parse unlocode-supplement.json.gz: %v", err)
	}
	rows := make([]b4PortFillRow, 0, 450)
	for _, row := range all {
		if strings.HasPrefix(row.Source, b4PortFillMarker) {
			rows = append(rows, row)
		}
	}
	return rows
}

func b4PortFillLoadPublishedRows(t *testing.T) map[string]b4PortFillPublishedRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode.json.gz) failed: %v", err)
	}
	result := make(map[string]b4PortFillPublishedRow, 120_000)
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
		result[code] = b4PortFillPublishedRow{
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

func TestPortCoordinateFill_Rows_FillOnlySeaPortsThatNoOtherSourcePlaces(t *testing.T) {
	rows := b4PortFillLoadRows(t)
	published := b4PortFillLoadPublishedRows(t)
	ports, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatalf("DefaultEngine().Ports() failed: %v", err)
	}

	if len(rows) != 414 {
		t.Fatalf("len(rows) = %d, want 414", len(rows))
	}

	sourceRe := regexp.MustCompile(`^Port fill, (World Port Index \d+ |Wikidata Q\d+ |GeoNames .+ geonameId \d+,)`)
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if _, dup := seen[row.Code]; dup {
			t.Fatalf("duplicate port fill code %q", row.Code)
		}
		seen[row.Code] = struct{}{}

		original, ok := published[row.Code]
		if !ok {
			t.Fatalf("%s not found in published unlocode.json.gz", row.Code)
		}
		if original.HasLon {
			t.Fatalf("%s is filled only because UNECE publishes no coordinate", row.Code)
		}
		if original.Functions&FuncSeaPort != FuncSeaPort {
			t.Fatalf("%s must be a sea port, got functions %v", row.Code, original.Functions)
		}
		if row.Name != original.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", row.Code, row.Name, original.Name)
		}
		candidates, err := ports.GetByCodeCandidates(row.Code)
		if err != nil {
			t.Fatalf("GetByCodeCandidates(%s) failed: %v", row.Code, err)
		}
		if len(candidates) != 0 {
			t.Fatalf("the port list does not place %s, got %d candidates", row.Code, len(candidates))
		}
		if !sourceRe.MatchString(row.Source) {
			t.Fatalf("%s must cite its source record, got %q", row.Code, row.Source)
		}
	}
}

func TestPortCoordinateFill_Rows_ResolveByCodeWithTheirSource(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	huelva := unLocodes.GetByCode("ESHUV")
	if huelva == nil || huelva.Coordinate == nil {
		t.Fatalf("ESHUV must exist with a coordinate")
	}
	wantCoord := Coordinate{Longitude: -6.95, Latitude: 37.25}
	if *huelva.Coordinate != wantCoord {
		t.Fatalf("ESHUV Coordinate = %+v, want %+v", *huelva.Coordinate, wantCoord)
	}
	wantPrefix := "Port fill, World Port Index 38220 Huelva, linked by UN/LOCODE"
	if !strings.HasPrefix(huelva.CoordinateSource, wantPrefix) {
		t.Fatalf("ESHUV CoordinateSource = %q, want prefix %q", huelva.CoordinateSource, wantPrefix)
	}

	resolved, err := Locate("ESHUV")
	if err != nil {
		t.Fatalf("Locate(ESHUV) failed: %v", err)
	}
	if resolved.Source != "unlocode" {
		t.Fatalf("resolved.Source = %q, want unlocode", resolved.Source)
	}
	if resolved.Coordinate != *huelva.Coordinate {
		t.Fatalf("resolved.Coordinate = %+v, want %+v", resolved.Coordinate, *huelva.Coordinate)
	}

	// A river port far from the coast is placed when its own record is confirmed in the code's province.
	nanjing := unLocodes.GetByCode("CNNJG")
	if nanjing == nil {
		t.Fatalf("CNNJG must exist")
	}
	if !strings.HasPrefix(nanjing.CoordinateSource, "Port fill, Wikidata Q2092124 Port of Nanjing") ||
		!strings.Contains(nanjing.CoordinateSource, "in its UN/LOCODE subdivision") {
		t.Fatalf("CNNJG CoordinateSource = %q, unexpected value", nanjing.CoordinateSource)
	}
}

func TestPortCoordinateFill_Namesakes_AreLeftUnplaced(t *testing.T) {
	codes := []string{
		"JPSAC", // Sai, Shimane: GeoNames' only Sai is in Aomori.
		"JPFAE", // Fukae, Nagasaki: its GeoNames link is Fukue, already placed as JPFUJ.
		"CNBLI", // Bali: Wikidata's and GeoNames' Bali lie outside the code's province.
		"PHTGL", // Taguilon/Ozamis: only Ozamiz, the city it is filed under, matches a source.
		"IDPAG", // Pagatan, Kalimantan: GeoNames links Central Kalimantan, but South Kalimantan has a coastal Pagatan too.
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			rec := unLocodes.GetByCode(code)
			if rec == nil {
				t.Fatalf("%s missing from UnLocodes", code)
			}
			if rec.Coordinate != nil {
				t.Fatalf("%s has no position its own record supports, got %+v", code, *rec.Coordinate)
			}
		})
	}
}
