package traderouter

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

const b4AirportCorrMarker = "OurAirports "

type b4AirportCorrRow struct {
	Code   string `json:"code"`
	Source string `json:"source"`
}

func b4AirportCorrLoadRows(t *testing.T) []b4AirportCorrRow {
	t.Helper()
	data, err := readEmbeddedGzip("unlocode-supplement.json.gz")
	if err != nil {
		t.Fatalf("readEmbeddedGzip(unlocode-supplement.json.gz) failed: %v", err)
	}
	var all []b4AirportCorrRow
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatalf("failed to parse unlocode-supplement.json.gz: %v", err)
	}
	rows := make([]b4AirportCorrRow, 0, 16)
	for _, row := range all {
		// Kocaeli (TRKCO) also cites OurAirports, but fills a code UNECE left without a position.
		if strings.HasPrefix(row.Source, b4AirportCorrMarker) && strings.Contains(row.Source, "; UNECE records ") {
			rows = append(rows, row)
		}
	}
	return rows
}

func TestAirportCoordinateCorrection_Rows_CiteTheAirportAndThePositionTheyReplace(t *testing.T) {
	rows := b4AirportCorrLoadRows(t)
	if len(rows) != 13 {
		t.Fatalf("len(rows) = %d, want 13", len(rows))
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	airportRe := regexp.MustCompile(`^OurAirports \S+ .+, IATA [A-Z]{3}; UNECE records .+; `)
	replacesRe := regexp.MustCompile(`replaces (UNECE|GeoNames \(geonameId \d+\) at) -?\d+\.\d{5},-?\d+\.\d{5}`)

	for _, row := range rows {
		if !airportRe.MatchString(row.Source) {
			t.Fatalf("%s must cite its airport, got %q", row.Code, row.Source)
		}
		if !replacesRe.MatchString(row.Source) {
			t.Fatalf("%s must name the position it replaces, got %q", row.Code, row.Source)
		}
		rec := unLocodes.GetByCode(row.Code)
		if rec == nil {
			t.Fatalf("%s missing from UnLocodes", row.Code)
		}
		if rec.Functions&FuncAirport != FuncAirport {
			t.Fatalf("%s must be an airport, got functions %v", row.Code, rec.Functions)
		}
	}
}

func TestAirportCoordinateCorrection_Locate_PlacesCorrectedAirportCodesAtTheirAirports(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"CVBVC", -22.89, 16.14},  // Boa Vista, Cape Verde; UNECE placed it at Boa Vista, Brazil.
		{"CNWAA", 106.80, 39.79},  // Wuhai, IATA WUA; UNECE placed it 1,404 km south-east.
		{"CNTEN", 109.31, 27.88},  // Tongren Fenghuang, Guizhou; UNECE placed it at Tongren, Qinghai.
		{"CNAKU", 80.29, 41.26},   // Aksu Hongqipo.
		{"CNGOQ", 94.79, 36.40},   // Golmud.
		{"BOVVI", -63.14, -17.64}, // Viru Viru, Santa Cruz.
		{"MXLTO", -111.35, 25.99}, // Loreto, Baja California Sur.
		{"COPPN", -76.61, 2.45},   // Popayan.
		{"PHCYZ", 121.75, 16.93},  // Cauayan, Isabela; GeoNames linked Cauayan, Negros Occidental.
		{"JPSHI", 125.14, 24.83},  // Shimojishima.
		{"SAELQ", 43.77, 26.30},   // Gassim, Prince Naif bin Abdulaziz.
		{"TZJRO", 37.07, -3.43},   // Kilimanjaro International.
		{"KRICN", 126.45, 37.47},  // Incheon, on Yeongjong Island; UNECE placed it 24 km east.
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
			if rec == nil || !strings.HasPrefix(rec.CoordinateSource, b4AirportCorrMarker) {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, rec.CoordinateSource, b4AirportCorrMarker)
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

func TestAirportCoordinateCorrection_Movement_RoutesAnAirLegToBoaVistaCapeVerdeNotBrazil(t *testing.T) {
	plan := PlanFrom(AirportWaypoint("PTLIS")).
		ThenTo(AirportWaypoint("CVBVC"), ModeAir)

	movement, err := CalculateMovementPlan(plan, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CalculateMovementPlan failed: %v", err)
	}

	// Lisbon to Boa Vista, Cape Verde is about 2,850 km; the old position in Brazil gave about 6,550 km.
	if movement.TotalLength < 2_500 || movement.TotalLength > 3_000 {
		t.Fatalf("movement.TotalLength = %v, want in [2500, 3000]", movement.TotalLength)
	}
}
