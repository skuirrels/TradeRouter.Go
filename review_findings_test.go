package traderouter

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestGeoJSON_FeatureCanBeReadBack(t *testing.T) {
	opts := NewOptions()
	opts.IncludePorts, opts.ReturnPassages, opts.ReturnSeaAreas = true, true, true
	for name, codes := range map[string][2]string{
		"LineString": {"CNSHA", "NLRTM"}, "MultiLineString": {"JPYOK", "USLAX"},
	} {
		f, err := CalculateByCode(codes[0], codes[1], opts)
		if err != nil {
			t.Fatal(err)
		}
		if f.Geometry.Type() != name {
			t.Fatalf("%v geometry = %s, want %s", codes, f.Geometry.Type(), name)
		}
		want, err := f.ToJSON(false)
		if err != nil {
			t.Fatal(err)
		}
		var back Feature
		if err := json.Unmarshal([]byte(want), &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back.Geometry, f.Geometry) {
			t.Errorf("%s geometry changed", name)
		}
		if got, err := back.ToJSON(false); err != nil || got != want {
			t.Errorf("%s: got %s, %v\nwant %s", name, got, err, want)
		}
	}
}

func TestGeoJSON_FeatureCollectionCanBeReadBack(t *testing.T) {
	res, err := CalculateMovementText("GBLGW to GBFXT Road\nGBFXT to CNSHG Sea", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(res.ToFeatureCollection())
	if err != nil {
		t.Fatal(err)
	}
	var back FeatureCollection
	if err := json.Unmarshal(want, &back); err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(back); err != nil || string(got) != string(want) {
		t.Fatalf("got %s, %v\nwant %s", got, err, want)
	}
}

func TestGeoJSON_ReadingRejectsBadInput(t *testing.T) {
	for _, bad := range []string{
		`{"type":"Feature","geometry":{"type":"LineString","coordinates":[[1],[2,3]]},"properties":{}}`,
		`{"type":"Feature","geometry":{"type":"LineString","coordinates":[[1,null],[2,3]]},"properties":{}}`,
		`{"type":"Feature","geometry":{"type":"MultiLineString","coordinates":[[[],[2,3]]]},"properties":{}}`,
		`{"type":"Feature","geometry":{"type":"Point","coordinates":[1,2]},"properties":{}}`,
		`{"type":"FeatureCollection","features":[]}`,
	} {
		var f Feature
		if err := json.Unmarshal([]byte(bad), &f); !errors.Is(err, ErrInvalidData) {
			t.Errorf("%s: error = %v, want ErrInvalidData", bad, err)
		}
	}
	var f Feature
	if err := json.Unmarshal([]byte(`{"type":"Feature","geometry":null,"properties":{"units":"km"}}`), &f); err != nil || f.Geometry != nil || f.Properties.Units != "km" {
		t.Errorf("null geometry: %+v, %v", f, err)
	}
	g, err := UnmarshalGeometry([]byte(`{"type":"LineString","coordinates":[[1,2,30],[3,4]]}`))
	if err != nil || !reflect.DeepEqual(g.Positions(), [][2]float64{{1, 2}, {3, 4}}) {
		t.Errorf("altitude: %v, %v", g, err)
	}
}

func TestPortDatabase_CountryFiltersCompareNamesInAnyScript(t *testing.T) {
	db, err := NewPortDatabase([]*Port{
		newTestPort("AAONE", "One", "中国", 1, 1, 1, "日本"),
		newTestPort("AATWO", "Two", "日本", 50, 50, 1, "Côte d'Ivoire"),
	})
	if err != nil {
		t.Fatal(err)
	}
	at := Coordinate{Longitude: 1, Latitude: 1}
	for _, tc := range []struct{ country, to, want string }{
		{"日本", "", "AATWO"}, {"中国", "", "AAONE"}, {"", "日本", "AAONE"}, {"", "CÔTE D’IVOIRE", "AATWO"},
	} {
		p, err := db.QueryClosestPort(at, false, tc.country, tc.to, true)
		if err != nil || p == nil || p.PortCode != tc.want {
			t.Errorf("%+v: got %+v, %v", tc, p, err)
		}
	}
	if p, _ := db.QueryClosestPort(at, false, "한국", "", true); p != nil {
		t.Errorf("unknown country matched %+v", p)
	}
}

func TestPortDatabase_NonStrictDropsOnlyFiltersThatMatchNothing(t *testing.T) {
	db, err := NewPortDatabase([]*Port{
		newTestPort("AAONE", "One", "Aland", 1, 1, 0, "X"),
		newTestPort("BBTWO", "Two", "Bland", 50, 50, 1, "Y"),
		newTestPort("BBTRI", "Three", "Bland", 60, 60, 1, "Z"),
	})
	if err != nil {
		t.Fatal(err)
	}
	at := Coordinate{Longitude: 1, Latitude: 1}
	for _, tc := range []struct {
		terminals         bool
		country, to, want string
	}{
		{true, "Aland", "", "BBTWO"},        // no Aland terminal: the country is dropped
		{false, "Bland", "Z", "BBTRI"},      // both match
		{false, "Bland", "X", "BBTWO"},      // no Bland port serves X: the destination is dropped
		{false, "Nowhere", "None", "AAONE"}, // nothing matches: all dropped
	} {
		p, err := db.QueryClosestPort(at, tc.terminals, tc.country, tc.to, false)
		if err != nil || p == nil || p.PortCode != tc.want {
			t.Errorf("%+v: got %+v, %v", tc, p, err)
		}
	}
}

func TestPortDatabase_FilteredLookupDoesNotAllocatePerPort(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatal(err)
	}
	at := Coordinate{Longitude: 2, Latitude: 49}
	for _, strict := range []bool{true, false} {
		if n := testing.AllocsPerRun(20, func() { _, _ = db.QueryClosestPort(at, true, "France", "China", strict) }); n > 10 {
			t.Errorf("strict %v: %v allocations", strict, n)
		}
	}
}

func TestKDTree_NthElementMatchesSorting(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 1; n < 120; n++ {
		for _, distinct := range []int{1, 2, 5, 1000} {
			in := make([]kdBuildEntry, n)
			sorted := make([]float64, n)
			for i := range in {
				in[i].vec.z = float64(rng.Intn(distinct))
				sorted[i] = in[i].vec.z
			}
			sort.Float64s(sorted)
			k := rng.Intn(n)
			selectNth := nthElement
			if rng.Intn(2) == 0 {
				selectNth = nthElementGrouped
			}
			selectNth(in, k, 2)
			for i, e := range in {
				if (i == k && e.vec.z != sorted[k]) || (i < k && e.vec.z > sorted[k]) || (i > k && e.vec.z < sorted[k]) {
					t.Fatalf("n=%d k=%d distinct=%d: element %d is %v, median %v", n, k, distinct, i, e.vec.z, sorted[k])
				}
			}
		}
	}
}

// Saint John is listed twice at one position. Every release so far returned CASJB.
func TestKDTree_KeepsTheChoiceBetweenPortsAtOnePosition(t *testing.T) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		t.Fatal(err)
	}
	listed, err := db.GetByCode("CASJB")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := db.FindNearestPort(listed.Coordinate); err != nil || p.PortCode != "CASJB" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func BenchmarkKDTree_BuildOnOneLatitude(b *testing.B) {
	items := make([]KDItem[int], 20_000)
	for i := range items {
		items[i] = KDItem[int]{Point: Coordinate{Longitude: float64(i) / 100, Latitude: 10}, Value: i}
	}
	for b.Loop() {
		if _, err := NewKDTree(items); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPortDatabase_ClosestByCountry(b *testing.B) {
	db, err := DefaultEngine().Ports()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := db.QueryClosestPort(Coordinate{Longitude: 2, Latitude: 49}, true, "France", "", true); err != nil {
			b.Fatal(err)
		}
	}
}

// Rounding used to report extra stays as short as 4e-11 km on this lane along the Equator.
func TestSeaAreas_RoundingDoesNotAddVisits(t *testing.T) {
	opts := NewOptions()
	opts.ReturnSeaAreas = true
	f, err := Calculate(
		Coordinate{Longitude: -62.51834911607598, Latitude: -12.569908637629517},
		Coordinate{Longitude: 177.28154158995835, Latitude: 3.562054420372604}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if areas := *f.Properties.TraversedSeaAreas; len(areas) != 2 {
		t.Fatalf("areas = %+v, want the 2 that TradeRouter.Net reports", areas)
	}
}

func TestDescribeFunctions_NamesFunctionsNoModeUses(t *testing.T) {
	for fn, want := range map[LocationFunctions]string{
		FuncNone:                                "no recorded function",
		FuncRoadTerminal | FuncPostalExchange:   "road terminal",
		FuncFixedTransport:                      "fixedtransport",
		FuncPostalExchange | FuncBorderCrossing: "postalexchange, bordercrossing",
		FuncBorderCrossing | 256:                "384",
	} {
		if got := describeFunctions(fn); got != want {
			t.Errorf("%d: got %q, want %q", fn, got, want)
		}
	}
}

func TestProviders_ErrorsNameTheStatusAndHideTheURL(t *testing.T) {
	respond := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>Bad gateway</html>"))
	}
	server := httptest.NewServer(http.HandlerFunc(respond))
	provider, err := NewOSRMRoadRouteProvider(server.Client(), strings.Replace(server.URL, "://", "://someone:secret@", 1), "driving", "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	res, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil || res.Status != RoadRouteUnavailable || !strings.Contains(res.Message, "HTTP 502") {
		t.Errorf("bad gateway: %+v, %v", res, err)
	}
	server.Close()
	res, err = provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil || !strings.HasPrefix(res.Message, "OSRM was unavailable: ") ||
		strings.Contains(res.Message, "someone") || strings.Contains(res.Message, "route/v1") {
		t.Errorf("connection refused: %+v, %v", res, err)
	}
}

type endlessReader struct{}

func (endlessReader) Read(p []byte) (int, error) { return len(p), nil }

func TestProviders_ResponseSizeIsLimited(t *testing.T) {
	if _, err := readProviderBody(endlessReader{}); err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Fatalf("error = %v", err)
	}
	if body, err := readProviderBody(strings.NewReader("{}")); err != nil || string(body) != "{}" {
		t.Fatalf("body = %q, %v", body, err)
	}
}

func TestAreaFeature_RejectsInvalidPreferredPorts(t *testing.T) {
	square := []Coordinate{{Longitude: 0, Latitude: 0}, {Longitude: 1, Latitude: 0}, {Longitude: 1, Latitude: 1}}
	for _, p := range []*PortProps{{PortID: " ", Share: 1}, {PortID: "BEANR"}, {PortID: "BEANR", Share: -1}} {
		if _, err := NewAreaFeature(square, "A", []*PortProps{p}); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%+v: error = %v, want ErrInvalidArgument", p, err)
		}
	}
}

func TestDatasets_BadInputIsAnErrorThatKeepsItsCause(t *testing.T) {
	_, err := readEmbeddedGzip("missing.gz")
	if !errors.Is(err, ErrInvalidData) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	const nodes = `"nodes":[[1,2],[3,4]]`
	for name, tc := range map[string]struct {
		parse func(string, []byte) (*MaritimeGraph, error)
		data  string
		want  string
	}{
		"no edges":      {parseMaritimeGraph, `{` + nodes + `}`, "0 edges"},
		"no nodes":      {parseRailGraph, `{"edges":[]}`, "0 nodes"},
		"cut short":     {parseMaritimeGraph, `{` + nodes + `,"edges":[[0,1,`, "expected number"},
		"empty":         {parseRailGraph, ``, "expected '{'"},
		"missing comma": {parseMaritimeGraph, `{"nodes":[[1,2] [3,4]]}`, "expected ']'"},
	} {
		if _, err := tc.parse(name, []byte(tc.data)); !errors.Is(err, ErrInvalidData) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want ErrInvalidData containing %q", name, err, tc.want)
		}
	}
	if _, err := parseMaritimeGraph("x", []byte(`{"nodes":[[1e999,2]]}`)); !errors.Is(err, strconv.ErrRange) {
		t.Errorf("cause lost: %v", err)
	}
	g, err := parseRailGraph("x", []byte(` { "extra" : {"a":[true,null,-1.5e3,"\"q"]}, "edges":[[0,1,2.5,0]], `+nodes+`, "owners":["UP"] } `))
	if err != nil || g.NodeCount() != 2 || g.EdgeCount() != 2 || g.GetPassage(1, 0) != "UP" {
		t.Errorf("graph = %+v, %v", g, err)
	}
}
