package traderouter

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestPassageDisplayNamesAndFilter(t *testing.T) {
	cases := map[string]string{
		PassageBabalmandab: "Bab-el-Mandeb",
		PassageOrmuz:       "Hormuz",
		PassageSouthAfrica: "Cape of Good Hope",
		PassageChili:       "Magellan Strait",
		PassageVolgaDon:    "Volga-Don Canal",
		PassageKiel:        "Kiel Canal",
	}
	for id, want := range cases {
		got, err := PassageDisplayName(id)
		if err != nil || got != want {
			t.Fatalf("PassageDisplayName(%q) = %q (%v), want %q", id, got, err, want)
		}
	}
	valid := FilterValidPassages([]string{"suez", "invalid_strait", "PANAMA", "gibraltar", "suez", "dardanelles"})
	if len(valid) != 4 || !slices.Contains(valid, "suez") || !slices.Contains(valid, "panama") ||
		!slices.Contains(valid, "gibraltar") || !slices.Contains(valid, "dardanelles") {
		t.Fatalf("unexpected filtered passages: %v", valid)
	}
}

func TestPassageRestrictionsAndDetours(t *testing.T) {
	origin := Coordinate{52.99, 25.01}
	dest := Coordinate{-61.87, 17.15}

	optsSuez := NewOptions()
	optsSuez.AppendOriginDestination = true
	optsSuez.AddRestrictions(PassageNorthwest, PassageChili)
	optsSuez.ReturnPassages = true
	rSuez, err := Calculate(origin, dest, optsSuez)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{PassageSuez, PassageOrmuz, PassageBabalmandab, PassageGibraltar} {
		if !slices.Contains(*rSuez.Properties.TraversedPassages, p) {
			t.Fatalf("expected %s in %v", p, *rSuez.Properties.TraversedPassages)
		}
	}

	optsCape := NewOptions()
	optsCape.AppendOriginDestination = true
	optsCape.AddRestrictions(PassageSuez)
	optsCape.ReturnPassages = true
	rCape, err := Calculate(origin, dest, optsCape)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{PassageOrmuz, PassageSouthAfrica} {
		if !slices.Contains(*rCape.Properties.TraversedPassages, p) {
			t.Fatalf("expected %s in %v", p, *rCape.Properties.TraversedPassages)
		}
	}

	// Blocked route returns null geometry and zero length
	optsBlocked := NewOptions()
	optsBlocked.AddRestrictions(PassageSuez, PassageGibraltar)
	rBlocked, err := Calculate(Coordinate{103.85457, 1.25760}, Coordinate{23.62904, 37.94056}, optsBlocked)
	if err != nil {
		t.Fatal(err)
	}
	if rBlocked.Geometry != nil || rBlocked.Properties.Length != 0 || rBlocked.Properties.DurationHours != 0 {
		t.Fatalf("expected blocked null geometry, got geom=%v len=%v", rBlocked.Geometry, rBlocked.Properties.Length)
	}
	j, _ := rBlocked.ToJSON(false)
	if !strings.Contains(j, `"geometry":null`) {
		t.Fatalf("expected null geometry in JSON: %s", j)
	}

	// Closing Suez on Rotterdam-Yokohama keeps Northwest closed unless AllowNorthwest
	optsNLRTM := NewOptions()
	optsNLRTM.AddRestrictions(PassageSuez)
	optsNLRTM.ReturnPassages = true
	viaPanama, err := CalculateByCode("NLRTM", "JPYOK", optsNLRTM)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(*viaPanama.Properties.TraversedPassages, PassageNorthwest) ||
		!slices.Contains(*viaPanama.Properties.TraversedPassages, PassagePanama) {
		t.Fatalf("unexpected Rotterdam-Yokohama passages: %v", *viaPanama.Properties.TraversedPassages)
	}

	optsArctic := NewOptions()
	optsArctic.AllowNorthwest = true
	optsArctic.ReturnPassages = true
	arctic, err := CalculateByCode("NLRTM", "JPYOK", optsArctic)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(*arctic.Properties.TraversedPassages, PassageNorthwest) {
		t.Fatalf("expected northwest in %v", *arctic.Properties.TraversedPassages)
	}

	optsArctic.AddRestrictions(PassageNorthwest)
	arcticBlocked, err := CalculateByCode("NLRTM", "JPYOK", optsArctic)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(*arcticBlocked.Properties.TraversedPassages, PassageNorthwest) {
		t.Fatalf("explicit restriction must override AllowNorthwest")
	}
}

func TestVolgaDonAndKielCanals(t *testing.T) {
	optsOpen := NewOptions()
	optsOpen.ReturnPassages = true
	vdOpen, err := CalculateByCode("AZBAK", "RUNVS", optsOpen)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*vdOpen.Properties.TraversedPassages, []string{PassageVolgaDon}) {
		t.Fatalf("unexpected Volga-Don passages: %v", *vdOpen.Properties.TraversedPassages)
	}
	optsVDClosed := NewOptions()
	optsVDClosed.AddRestrictions(PassageVolgaDon)
	vdClosed, err := CalculateByCode("AZBAK", "RUNVS", optsVDClosed)
	if err != nil || vdClosed.Geometry != nil {
		t.Fatalf("expected Volga-Don closed to block route, got geom=%v err=%v", vdClosed.Geometry, err)
	}
	if _, err := CalculateMovementText("Port AZBAK to Port RUNVS Sea", nil, optsVDClosed, nil, nil, nil); !errors.Is(err, ErrInvalidOperation) {
		t.Fatalf("expected ErrInvalidOperation for blocked sea leg, got %v", err)
	}

	kielCases := []struct {
		from, to string
		min, max float64
		skagenKm float64
	}{
		{"DEHAM", "DKFRC", 350, 450, 956.3},
		{"DEHAM", "PLSZZ", 450, 650, 1177.8},
	}
	for _, tc := range kielCases {
		open, err := CalculateByCode(tc.from, tc.to, optsOpen)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(*open.Properties.TraversedPassages, []string{PassageKiel}) ||
			open.Properties.Length < tc.min || open.Properties.Length > tc.max {
			t.Fatalf("%s->%s Kiel open mismatch: len=%.1f passages=%v", tc.from, tc.to, open.Properties.Length, *open.Properties.TraversedPassages)
		}
		optsKielClosed := NewOptions()
		optsKielClosed.AddRestrictions(PassageKiel)
		optsKielClosed.ReturnPassages = true
		closed, err := CalculateByCode(tc.from, tc.to, optsKielClosed)
		if err != nil {
			t.Fatal(err)
		}
		almostEqual(t, closed.Properties.Length, tc.skagenKm, 0.1, tc.from+"->"+tc.to+" Skagen")
	}

	// Non-Kiel routes unchanged
	unchanged := []struct {
		from, to string
		km       float64
	}{
		{"NLRTM", "SGSIN", 15521.4},
		{"DEHAM", "USNYC", 6479.9},
		{"DEHAM", "GBFXT", 688.0},
		{"DEHAM", "NLRTM", 574.9},
		{"DEHAM", "NOBGO", 1010.3},
		{"PLGDN", "FIHEL", 791.7},
		{"DKAAR", "SESTO", 1007.3},
		{"SEGOT", "NOOSL", 278.7},
	}
	optsKielClosed := NewOptions()
	optsKielClosed.AddRestrictions(PassageKiel)
	optsKielClosed.ReturnPassages = true
	for _, tc := range unchanged {
		open, _ := CalculateByCode(tc.from, tc.to, optsOpen)
		closed, _ := CalculateByCode(tc.from, tc.to, optsKielClosed)
		almostEqual(t, open.Properties.Length, tc.km, 0.1, tc.from+"->"+tc.to)
		if closed.Properties.Length != open.Properties.Length {
			t.Fatalf("%s->%s changed when Kiel closed: %v vs %v", tc.from, tc.to, open.Properties.Length, closed.Properties.Length)
		}
	}

	// Rendsburg on the canal is isolated when Kiel is closed
	renOpen, _ := CalculateByCode("DEREN", "NLRTM", optsOpen)
	renClosed, _ := CalculateByCode("DEREN", "NLRTM", optsKielClosed)
	if !slices.Equal(*renOpen.Properties.TraversedPassages, []string{PassageKiel}) || renClosed.Geometry != nil {
		t.Fatalf("DEREN Kiel check failed")
	}
}
