package traderouter

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func b2At(t *testing.T, code string) Coordinate {
	t.Helper()
	loc, err := Locate(code)
	if err != nil {
		t.Fatalf("Locate(%q) error: %v", code, err)
	}
	return loc.Coordinate
}

func b2AssertStringSliceEquivalent(t *testing.T, got, want []string, label string) {
	t.Helper()
	g := slices.Clone(got)
	w := slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Fatalf("%s: got %v, want equivalent to %v", label, got, want)
	}
}

func b2AssertStringSetEquivalent(t *testing.T, got map[string]struct{}, want []string, label string) {
	t.Helper()
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	b2AssertStringSliceEquivalent(t, keys, want, label)
}

func b2MaxLat(t *testing.T, geom Geometry) float64 {
	t.Helper()
	if geom == nil {
		t.Fatalf("expected non-nil geometry")
	}
	positions := geom.Positions()
	if len(positions) == 0 {
		t.Fatalf("expected non-empty geometry positions")
	}
	maxLat := math.Inf(-1)
	for _, pos := range positions {
		if pos[1] > maxLat {
			maxLat = pos[1]
		}
	}
	return maxLat
}

func TestPassageRestriction_DisplayName_UsesRecognizableGeographicNames(t *testing.T) {
	cases := []struct {
		passage  string
		expected string
	}{
		{PassageBabalmandab, "Bab-el-Mandeb"},
		{PassageOrmuz, "Hormuz"},
		{PassageSouthAfrica, "Cape of Good Hope"},
		{PassageChili, "Magellan Strait"},
		{PassageVolgaDon, "Volga-Don Canal"},
		{PassageKiel, "Kiel Canal"},
	}

	for _, tc := range cases {
		t.Run(tc.passage, func(t *testing.T) {
			got, err := PassageDisplayName(tc.passage)
			if err != nil {
				t.Fatalf("PassageDisplayName(%q) unexpected error: %v", tc.passage, err)
			}
			if got != tc.expected {
				t.Fatalf("PassageDisplayName(%q) = %q, want %q", tc.passage, got, tc.expected)
			}
		})
	}
}

func TestPassageRestriction_ValidPassages_Filter_ShouldOnlyKeepKnownPassages(t *testing.T) {
	input := []string{"suez", "invalid_strait", "PANAMA", "gibraltar", "suez", "dardanelles"}
	valid := FilterValidPassages(input)

	for _, expected := range []string{"suez", "panama", "gibraltar", "dardanelles"} {
		if !slices.Contains(valid, expected) {
			t.Fatalf("expected %q in filtered passages %v", expected, valid)
		}
	}
	if slices.Contains(valid, "invalid_strait") {
		t.Fatalf("did not expect invalid_strait in filtered passages %v", valid)
	}
	if len(valid) != 4 {
		t.Fatalf("len(valid) = %d, want 4 (%v)", len(valid), valid)
	}
}

func TestPassageRestriction_TestPassages_SuezRoute_TraversedPassagesMatch(t *testing.T) {
	origin := Coordinate{Longitude: 52.99, Latitude: 25.01}
	dest := Coordinate{Longitude: -61.87, Latitude: 17.15}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.AddRestrictions(PassageNorthwest, PassageChili)
	opts.ReturnPassages = true

	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	b2AssertStringSliceEquivalent(t, *route.Properties.TraversedPassages,
		[]string{PassageSuez, PassageOrmuz, PassageBabalmandab, PassageGibraltar},
		"Suez route traversed passages")
}

func TestPassageRestriction_TestRestrictionPassage_AvoidSuez_RoutesViaSouthAfrica(t *testing.T) {
	origin := Coordinate{Longitude: 52.99, Latitude: 25.01}
	dest := Coordinate{Longitude: -61.87, Latitude: 17.15}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.AddRestrictions(PassageSuez)
	opts.ReturnPassages = true

	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	b2AssertStringSliceEquivalent(t, *route.Properties.TraversedPassages,
		[]string{PassageOrmuz, PassageSouthAfrica},
		"Avoid Suez traversed passages")
}

func TestPassageRestriction_TestTransPacific_ViaPanama(t *testing.T) {
	origin := Coordinate{Longitude: 140.02, Latitude: 35.51}
	dest := Coordinate{Longitude: -97.36, Latitude: 27.81}

	opts := NewOptions()
	opts.AppendOriginDestination = true
	opts.ReturnPassages = true

	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	if !slices.Contains(*route.Properties.TraversedPassages, PassagePanama) {
		t.Fatalf("expected %s in %v", PassagePanama, *route.Properties.TraversedPassages)
	}
}

func TestPassageRestriction_TestRestrictedPaths_WhenBlocked_ReturnsNullGeometryAndZeroLength(t *testing.T) {
	// Route from Singapore to Piraeus with both Suez and Gibraltar restricted
	origin := Coordinate{Longitude: 103.85457, Latitude: 1.25760}
	dest := Coordinate{Longitude: 23.62904, Latitude: 37.94056}

	opts := NewOptions()
	opts.AddRestrictions(PassageSuez, PassageGibraltar)
	opts.ReturnPassages = true

	route, err := Calculate(origin, dest, opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Geometry != nil {
		t.Fatalf("expected nil geometry, got %v", route.Geometry)
	}
	if route.Properties.Length != 0.0 {
		t.Fatalf("Length = %v, want 0.0", route.Properties.Length)
	}
	if route.Properties.DurationHours != 0.0 {
		t.Fatalf("DurationHours = %v, want 0.0", route.Properties.DurationHours)
	}
}

func TestPassageRestriction_ClosingSuezOnly_RotterdamToYokohama_DoesNotOpenNorthwest(t *testing.T) {
	opts := NewOptions()
	opts.AddRestrictions(PassageSuez)
	opts.ReturnPassages = true

	viaOptions, err := CalculateByCode("NLRTM", "JPYOK", opts)
	if err != nil {
		t.Fatalf("CalculateByCode error: %v", err)
	}

	optsHelper := NewOptions()
	optsHelper.AddRestrictions(PassageSuez)
	optsHelper.ReturnPassages = true

	viaHelper, err := Calculate(b2At(t, "NLRTM"), b2At(t, "JPYOK"), optsHelper)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}

	for i, route := range []*Feature{viaOptions, viaHelper} {
		if route.Geometry == nil {
			t.Fatalf("route[%d]: expected non-nil geometry", i)
		}
		if route.Properties.TraversedPassages == nil {
			t.Fatalf("route[%d]: expected non-nil TraversedPassages", i)
		}
		passages := *route.Properties.TraversedPassages
		for _, forbidden := range []string{PassageNorthwest, PassageBering, PassageSuez} {
			if slices.Contains(passages, forbidden) {
				t.Fatalf("route[%d]: did not expect %s in %v", i, forbidden, passages)
			}
		}
		if !slices.Contains(passages, PassagePanama) {
			t.Fatalf("route[%d]: expected %s in %v", i, PassagePanama, passages)
		}
	}
}

func TestPassageRestriction_AllowNorthwest_RotterdamToYokohama_UsesArcticLanes(t *testing.T) {
	opts := NewOptions()
	opts.ReturnPassages = true
	opts.AllowNorthwest = true

	route, err := Calculate(b2At(t, "NLRTM"), b2At(t, "JPYOK"), opts)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	if !slices.Contains(*route.Properties.TraversedPassages, PassageNorthwest) {
		t.Fatalf("expected %s in %v", PassageNorthwest, *route.Properties.TraversedPassages)
	}
}

func TestPassageRestriction_AllowNorthwest_WhenNorthwestIsAlsoRestricted_KeepsItClosed(t *testing.T) {
	opts := NewOptions()
	opts.AddRestrictions(PassageNorthwest)
	opts.AllowNorthwest = true
	opts.ReturnPassages = true

	route, err := CalculateByCode("NLRTM", "JPYOK", opts)
	if err != nil {
		t.Fatalf("CalculateByCode error: %v", err)
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	if slices.Contains(*route.Properties.TraversedPassages, PassageNorthwest) {
		t.Fatalf("did not expect %s in %v", PassageNorthwest, *route.Properties.TraversedPassages)
	}
}

func TestPassageRestriction_GetClosedPassages_AddsNorthwestUnlessAllowed(t *testing.T) {
	options := NewOptions()
	options.AddRestrictions(PassageSuez)

	b2AssertStringSetEquivalent(t, options.Restrictions, []string{PassageSuez}, "options.Restrictions")
	closed, err := options.ClosedPassages()
	if err != nil {
		t.Fatalf("ClosedPassages error: %v", err)
	}
	b2AssertStringSetEquivalent(t, closed, []string{PassageSuez, PassageNorthwest}, "options.ClosedPassages")

	options.AllowNorthwest = true
	clone, err := options.Clone()
	if err != nil {
		t.Fatalf("Clone error: %v", err)
	}
	if !clone.AllowNorthwest {
		t.Fatalf("clone.AllowNorthwest = false, want true")
	}
	cloneClosed, err := clone.ClosedPassages()
	if err != nil {
		t.Fatalf("clone.ClosedPassages error: %v", err)
	}
	b2AssertStringSetEquivalent(t, cloneClosed, []string{PassageSuez}, "clone.ClosedPassages")
}

func TestPassageRestriction_VolgaDon_IsOpenByDefaultAndReportedOutOfTheCaspian(t *testing.T) {
	opts := NewOptions()
	opts.ReturnPassages = true

	route, err := CalculateByCode("AZBAK", "RUNVS", opts) // Baku to Novorossiysk
	if err != nil {
		t.Fatalf("CalculateByCode error: %v", err)
	}
	defaultClosed, err := NewOptions().ClosedPassages()
	if err != nil {
		t.Fatalf("ClosedPassages error: %v", err)
	}
	if _, closed := defaultClosed[PassageVolgaDon]; closed {
		t.Fatalf("expected %s to be open by default, closed=%v", PassageVolgaDon, defaultClosed)
	}
	if route.Geometry == nil {
		t.Fatalf("expected non-nil geometry")
	}
	if route.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil TraversedPassages")
	}
	b2AssertStringSliceEquivalent(t, *route.Properties.TraversedPassages, []string{PassageVolgaDon}, "AZBAK->RUNVS passages")
}

func TestPassageRestriction_VolgaDon_Closed_LeavesNoRouteOutOfTheCaspian(t *testing.T) {
	options := NewOptions()
	options.AddRestrictions(PassageVolgaDon)

	route, err := CalculateByCode("AZBAK", "RUNVS", options)
	if err != nil {
		t.Fatalf("CalculateByCode error: %v", err)
	}
	if route.Geometry != nil {
		t.Fatalf("expected nil geometry, got %v", route.Geometry)
	}
	if route.Properties.Length != 0.0 {
		t.Fatalf("Length = %v, want 0.0", route.Properties.Length)
	}
	_, err = CalculateMovementText("Port AZBAK to Port RUNVS Sea", nil, options, nil, nil, nil)
	assertErrIs(t, err, ErrInvalidOperation, "no sea route between AZBAK and RUNVS")
}

func TestPassageRestriction_VolgaDon_Closed_KeepsTheLowerVolgaAndDonOnTheirOwnSeas(t *testing.T) {
	cases := []struct {
		origin      string
		destination string
	}{
		{"AZBAK", "RUASF"}, // Baku to Astrakhan, up the lower Volga
		{"RURND", "RUNVS"}, // Rostov-on-Don to Novorossiysk, down the lower Don
		{"AZBAK", "KZAAU"}, // Baku to Aktau
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_%s", tc.origin, tc.destination), func(t *testing.T) {
			openOpts := NewOptions()
			openOpts.ReturnPassages = true
			open, err := CalculateByCode(tc.origin, tc.destination, openOpts)
			if err != nil {
				t.Fatalf("CalculateByCode open error: %v", err)
			}

			closedOpts := NewOptions()
			closedOpts.AddRestrictions(PassageVolgaDon)
			closedOpts.ReturnPassages = true
			closed, err := CalculateByCode(tc.origin, tc.destination, closedOpts)
			if err != nil {
				t.Fatalf("CalculateByCode closed error: %v", err)
			}

			if open.Properties.TraversedPassages == nil || len(*open.Properties.TraversedPassages) != 0 {
				t.Fatalf("expected empty TraversedPassages, got %v", open.Properties.TraversedPassages)
			}
			if closed.Geometry == nil {
				t.Fatalf("expected non-nil closed geometry")
			}
			if closed.Properties.Length != open.Properties.Length {
				t.Fatalf("closed length %v != open length %v", closed.Properties.Length, open.Properties.Length)
			}
		})
	}
}

func TestPassageRestriction_Kiel_IsOpenByDefaultAndShortensElbeToBalticRoutes(t *testing.T) {
	cases := []struct {
		origin      string
		destination string
		minKm       float64
		maxKm       float64
		skagenKm    float64
	}{
		{"DEHAM", "DKFRC", 350, 450, 956.3},  // Hamburg to Fredericia
		{"DEHAM", "PLSZZ", 450, 650, 1177.8}, // Hamburg to Szczecin
	}

	defaultClosed, err := NewOptions().ClosedPassages()
	if err != nil {
		t.Fatalf("ClosedPassages error: %v", err)
	}
	if _, closed := defaultClosed[PassageKiel]; closed {
		t.Fatalf("expected %s to be open by default, closed=%v", PassageKiel, defaultClosed)
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_%s", tc.origin, tc.destination), func(t *testing.T) {
			openOpts := NewOptions()
			openOpts.ReturnPassages = true
			open, err := CalculateByCode(tc.origin, tc.destination, openOpts)
			if err != nil {
				t.Fatalf("CalculateByCode open error: %v", err)
			}

			closedOpts := NewOptions()
			closedOpts.AddRestrictions(PassageKiel)
			closedOpts.ReturnPassages = true
			closed, err := CalculateByCode(tc.origin, tc.destination, closedOpts)
			if err != nil {
				t.Fatalf("CalculateByCode closed error: %v", err)
			}

			if open.Properties.TraversedPassages == nil {
				t.Fatalf("expected non-nil open TraversedPassages")
			}
			b2AssertStringSliceEquivalent(t, *open.Properties.TraversedPassages, []string{PassageKiel}, "open passages")
			if open.Properties.Length < tc.minKm || open.Properties.Length > tc.maxKm {
				t.Fatalf("open Length = %v, want in [%v, %v]", open.Properties.Length, tc.minKm, tc.maxKm)
			}
			if maxLat := b2MaxLat(t, open.Geometry); maxLat >= 56.0 {
				t.Fatalf("open max latitude = %v, want < 56.0", maxLat)
			}

			// Closed, the route goes back round Skagen, at 57.7 N, with its 2.6.1 length.
			if closed.Properties.TraversedPassages == nil || len(*closed.Properties.TraversedPassages) != 0 {
				t.Fatalf("expected empty closed TraversedPassages, got %v", closed.Properties.TraversedPassages)
			}
			almostEqual(t, closed.Properties.Length, tc.skagenKm, 0.1, tc.origin+"->"+tc.destination+" Skagen length")
			if maxLat := b2MaxLat(t, closed.Geometry); maxLat <= 57.5 {
				t.Fatalf("closed max latitude = %v, want > 57.5", maxLat)
			}
		})
	}
}

func TestPassageRestriction_Kiel_LeavesRoutesThatDoNotUseItUnchanged(t *testing.T) {
	cases := []struct {
		origin      string
		destination string
		expectedKm  float64
	}{
		{"NLRTM", "SGSIN", 15521.4}, // Rotterdam to Singapore
		{"DEHAM", "USNYC", 6479.9},  // Hamburg to New York
		{"DEHAM", "GBFXT", 688.0},   // Hamburg to Felixstowe
		{"DEHAM", "NLRTM", 574.9},   // Hamburg to Rotterdam
		{"DEHAM", "NOBGO", 1010.3},  // Hamburg to Bergen
		{"PLGDN", "FIHEL", 791.7},   // Gdansk to Helsinki
		{"DKAAR", "SESTO", 1007.3},  // Aarhus to Stockholm
		{"SEGOT", "NOOSL", 278.7},   // Gothenburg to Oslo
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s_%s", tc.origin, tc.destination), func(t *testing.T) {
			openOpts := NewOptions()
			openOpts.ReturnPassages = true
			open, err := CalculateByCode(tc.origin, tc.destination, openOpts)
			if err != nil {
				t.Fatalf("CalculateByCode open error: %v", err)
			}

			closedOpts := NewOptions()
			closedOpts.AddRestrictions(PassageKiel)
			closedOpts.ReturnPassages = true
			closed, err := CalculateByCode(tc.origin, tc.destination, closedOpts)
			if err != nil {
				t.Fatalf("CalculateByCode closed error: %v", err)
			}

			if open.Properties.TraversedPassages == nil {
				t.Fatalf("expected non-nil open TraversedPassages")
			}
			if slices.Contains(*open.Properties.TraversedPassages, PassageKiel) {
				t.Fatalf("did not expect %s in %v", PassageKiel, *open.Properties.TraversedPassages)
			}
			almostEqual(t, open.Properties.Length, tc.expectedKm, 0.1, tc.origin+"->"+tc.destination)
			if closed.Properties.Length != open.Properties.Length {
				t.Fatalf("closed length %v != open length %v", closed.Properties.Length, open.Properties.Length)
			}
		})
	}
}

func TestPassageRestriction_Kiel_Closed_KeepsPortsBesideTheCanalOnTheirOwnSeas(t *testing.T) {
	ports := []string{
		"DEBRB", // Brunsbuettel, at the Elbe end
		"DEKEL", // Kiel, at the Baltic end
		"DEHUS", // Husum, on the North Sea
		"DETOE", // Toenning, on the North Sea
		"DEECK", // Eckernfoerde, on the Baltic
		"DESLS", // Schleswig, on the Baltic
	}

	for _, port := range ports {
		t.Run(port, func(t *testing.T) {
			options := NewOptions()
			options.AddRestrictions(PassageKiel)
			options.ReturnPassages = true

			toRotterdam, err := CalculateByCode(port, "NLRTM", options)
			if err != nil {
				t.Fatalf("CalculateByCode(%s, NLRTM) error: %v", port, err)
			}
			toGdansk, err := CalculateByCode(port, "PLGDN", options)
			if err != nil {
				t.Fatalf("CalculateByCode(%s, PLGDN) error: %v", port, err)
			}

			if toRotterdam.Geometry == nil {
				t.Fatalf("%s->NLRTM: expected non-nil geometry", port)
			}
			if toGdansk.Geometry == nil {
				t.Fatalf("%s->PLGDN: expected non-nil geometry", port)
			}
			if toRotterdam.Properties.TraversedPassages == nil || len(*toRotterdam.Properties.TraversedPassages) != 0 {
				t.Fatalf("%s->NLRTM: expected empty TraversedPassages, got %v", port, toRotterdam.Properties.TraversedPassages)
			}
			if toGdansk.Properties.TraversedPassages == nil || len(*toGdansk.Properties.TraversedPassages) != 0 {
				t.Fatalf("%s->PLGDN: expected empty TraversedPassages, got %v", port, toGdansk.Properties.TraversedPassages)
			}
		})
	}
}

func TestPassageRestriction_Kiel_Closed_LeavesRendsburgOnTheCanalWithoutARoute(t *testing.T) {
	openOpts := NewOptions()
	openOpts.ReturnPassages = true
	open, err := CalculateByCode("DEREN", "NLRTM", openOpts)
	if err != nil {
		t.Fatalf("CalculateByCode open error: %v", err)
	}

	closedOpts := NewOptions()
	closedOpts.AddRestrictions(PassageKiel)
	closed, err := CalculateByCode("DEREN", "NLRTM", closedOpts)
	if err != nil {
		t.Fatalf("CalculateByCode closed error: %v", err)
	}

	if open.Properties.TraversedPassages == nil {
		t.Fatalf("expected non-nil open TraversedPassages")
	}
	b2AssertStringSliceEquivalent(t, *open.Properties.TraversedPassages, []string{PassageKiel}, "DEREN->NLRTM open passages")
	if closed.Geometry != nil {
		t.Fatalf("expected nil closed geometry, got %v", closed.Geometry)
	}
}
