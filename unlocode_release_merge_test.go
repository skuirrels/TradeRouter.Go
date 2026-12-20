package traderouter

import (
	"strings"
	"testing"
)

// Codes added add-only from the UNECE 2025-1 release by tools/merge-unlocode-release.py.

func TestUnLocodeReleaseMerge_Database_HoldsTheOriginalImportPlusTheAddedCodes(t *testing.T) {
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}
	if unLocodes.Count() != 116_022 {
		t.Fatalf("UnLocodes.Count() = %d, want 116022", unLocodes.Count())
	}
	if unLocodes.CountWithCoordinates() != 113_543 {
		t.Fatalf("UnLocodes.CountWithCoordinates() = %d, want 113543", unLocodes.CountWithCoordinates())
	}
}

func TestUnLocodeReleaseMerge_Locate_ResolvesAddedCodesAtTheirUnecePosition(t *testing.T) {
	cases := []struct {
		code      string
		name      string
		lon       float64
		lat       float64
		functions LocationFunctions
	}{
		{"ZAZCO", "Malmesbury", 18.73333, -33.45, FuncMultimodal},
		{"DEAL9", "Allach", 11.45, 48.2, FuncMultimodal},
		{"THCHO", "Chonburi", 100.98333, 13.36667, FuncMultimodal},
		{"VNTNT", "Tay Ninh", 106.1, 11.3, FuncMultimodal},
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
			if record.Name != tc.name {
				t.Fatalf("record.Name = %q, want %q", record.Name, tc.name)
			}
			if record.Functions != tc.functions {
				t.Fatalf("record.Functions = %v, want %v", record.Functions, tc.functions)
			}
			if record.CoordinateSource != "UNECE" {
				t.Fatalf("record.CoordinateSource = %q, want UNECE", record.CoordinateSource)
			}

			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "unlocode" {
				t.Fatalf("resolved.Source = %q, want unlocode", resolved.Source)
			}
			wantCoord := Coordinate{Longitude: tc.lon, Latitude: tc.lat}
			if resolved.Coordinate != wantCoord {
				t.Fatalf("resolved.Coordinate = %+v, want %+v", resolved.Coordinate, wantCoord)
			}
		})
	}
}

func TestUnLocodeReleaseMerge_Locate_KeepsExistingCodesAsTheyWere(t *testing.T) {
	// Bloemfontein was in the original import and keeps its UNECE position.
	resolved, err := Locate("ZABFN")
	if err != nil {
		t.Fatalf("Locate(ZABFN) failed: %v", err)
	}
	wantCoord := Coordinate{Longitude: 26.2, Latitude: -29.13333}
	if resolved.Coordinate != wantCoord {
		t.Fatalf("resolved.Coordinate = %+v, want %+v", resolved.Coordinate, wantCoord)
	}
}

func TestUnLocodeReleaseMerge_Locate_LeavesPortListCodesToThePortList(t *testing.T) {
	cases := []struct {
		code     string
		portName string
	}{
		{"NOKRN", "Kristiansund"}, // 2025-1 adds NOKRN as Kroderen, 300 km inland.
		{"NLWIL", "Willemstad"},   // 2025-1 adds NLWIL as Wilp.
		{"UASVP", "Sevastopol"},
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			if rec := unLocodes.GetByCode(tc.code); rec != nil {
				t.Fatalf("UnLocodes.GetByCode(%s) = %+v, want nil (the merge does not add codes the port list uses)", tc.code, rec)
			}
			resolved, err := Locate(tc.code)
			if err != nil {
				t.Fatalf("Locate(%s) failed: %v", tc.code, err)
			}
			if resolved.Source != "ports" {
				t.Fatalf("resolved.Source = %q, want ports", resolved.Source)
			}
			if !strings.HasPrefix(resolved.Name, tc.portName) {
				t.Fatalf("resolved.Name = %q, want prefix %q", resolved.Name, tc.portName)
			}
		})
	}
}

func TestUnLocodeReleaseMerge_AddedCodes_WithACoordinateFarOutsideTheirCountry_IgnoreTheUneceValue(t *testing.T) {
	cases := []struct {
		code string
		lon  float64
		lat  float64
	}{
		{"CZBYT", 17.19, 49.54}, // Bystrocice, published at 171.33E.
		{"LKHET", 80.48, 7.51},  // Hettimulla, Sri Lanka, published at 80.08W.
		{"LKWLP", 79.89, 6.94},  // Wellampitiya, published at 0,0.
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			// The merge held the UNECE coordinate back; the added-code fill places the code from its GeoNames link.
			record := unLocodes.GetByCode(tc.code)
			if record == nil || record.Coordinate == nil {
				t.Fatalf("%s missing from UnLocodes or has nil Coordinate", tc.code)
			}
			if !strings.HasPrefix(record.CoordinateSource, "Added fill, GeoNames ") {
				t.Fatalf("%s CoordinateSource = %q, want prefix %q", tc.code, record.CoordinateSource, "Added fill, GeoNames ")
			}
			distKm, err := DistanceKm(*record.Coordinate, Coordinate{Longitude: tc.lon, Latitude: tc.lat})
			if err != nil {
				t.Fatalf("DistanceKm failed: %v", err)
			}
			if !(distKm < 2.0) {
				t.Fatalf("distance for %s = %v km, want < 2.0 km", tc.code, distKm)
			}
		})
	}
}
