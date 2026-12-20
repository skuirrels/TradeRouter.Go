package traderouter

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// Pickup, two sea legs (the second crosses the antimeridian, so its geometry is a MultiLineString) and delivery.
const b1TranspacificMovement = "Pickup GBLGW to Port GBFXT Road\n" +
	"Port GBFXT to Port CNSHG Sea\n" +
	"Port CNSHG to Port USLAX Sea\n" +
	"Delivery from port USLAX to place USPHX Road"

func b1SeaDetailOptions() *Options {
	opts := NewOptions()
	opts.ReturnPassages = true
	opts.ReturnSeaAreas = true
	return opts
}

func b1MarshalJSON(t *testing.T, v any, writeIndented bool) string {
	t.Helper()
	var (
		b   []byte
		err error
	)
	if writeIndented {
		b, err = json.MarshalIndent(v, "", "  ")
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		t.Fatalf("json marshal error: %v", err)
	}
	return string(b)
}

func TestMovementJson_MatchesReflectionSerialization(t *testing.T) {
	for _, writeIndented := range []bool{false, true} {
		t.Run(fmt.Sprintf("indented_%v", writeIndented), func(t *testing.T) {
			result, err := CalculateMovementText(
				b1TranspacificMovement,
				nil,
				b1SeaDetailOptions(),
				nil,
				f64Ptr(12.0),
				f64Ptr(2.0),
			)
			if err != nil {
				t.Fatalf("CalculateMovementText error: %v", err)
			}
			collection := result.ToFeatureCollection()

			if _, ok := result.Legs[2].Feature.Geometry.(*MultiLineString); !ok {
				t.Fatalf("expected leg 2 geometry to be *MultiLineString (fixture must cover both geometry types), got %T", result.Legs[2].Feature.Geometry)
			}
			if result.Legs[1].Feature.Properties.TraversedSeaAreas == nil || len(*result.Legs[1].Feature.Properties.TraversedSeaAreas) == 0 {
				t.Fatalf("expected leg 1 TraversedSeaAreas to be non-empty")
			}
			if result.Legs[1].Feature.Properties.PortOrigin == nil {
				t.Fatalf("expected leg 1 PortOrigin to be non-nil")
			}

			got, err := result.ToJSON(writeIndented)
			if err != nil {
				t.Fatalf("ToJSON error: %v", err)
			}
			want := b1MarshalJSON(t, collection, writeIndented)
			if got != want {
				t.Fatalf("result.ToJSON(%v) does not match json.Marshal of FeatureCollection", writeIndented)
			}
		})
	}
}

func TestPortToPortFeatureJson_MatchesReflectionSerialization(t *testing.T) {
	for _, writeIndented := range []bool{false, true} {
		t.Run(fmt.Sprintf("indented_%v", writeIndented), func(t *testing.T) {
			opts := NewOptions()
			opts.IncludePorts = true
			opts.ReturnPassages = true
			opts.ReturnSeaAreas = true

			feature, err := Calculate(
				Coordinate{Longitude: 121.8, Latitude: 31.2},
				Coordinate{Longitude: -118.3, Latitude: 33.7},
				opts,
			)
			if err != nil {
				t.Fatalf("Calculate error: %v", err)
			}

			got, err := feature.ToJSON(writeIndented)
			if err != nil {
				t.Fatalf("ToJSON error: %v", err)
			}
			want := b1MarshalJSON(t, feature, writeIndented)
			if got != want {
				t.Fatalf("feature.ToJSON(%v) does not match json.Marshal", writeIndented)
			}

			compact, err := feature.ToJSON(false)
			if err != nil {
				t.Fatalf("ToJSON(false) error: %v", err)
			}
			if compact != b1MarshalJSON(t, feature, false) {
				t.Fatalf("feature.ToJSON(false) does not match compact json.Marshal")
			}
		})
	}
}

func TestGeometryRoundTripsThroughItsConverter(t *testing.T) {
	feature, err := Calculate(
		Coordinate{Longitude: 121.8, Latitude: 31.2},
		Coordinate{Longitude: -118.3, Latitude: 33.7},
		nil,
	)
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	rawJSON, err := feature.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}

	var doc struct {
		Geometry json.RawMessage `json:"geometry"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &doc); err != nil {
		t.Fatalf("Unmarshal feature error: %v", err)
	}
	geometry, err := UnmarshalGeometry(doc.Geometry)
	if err != nil {
		t.Fatalf("UnmarshalGeometry error: %v", err)
	}
	if geometry == nil {
		t.Fatalf("expected non-nil geometry")
	}
	if !reflect.DeepEqual(geometry.Positions(), feature.Geometry.Positions()) {
		t.Fatalf("round-tripped positions differ from original")
	}
}

func TestLineStringCoordinates_AreWrittenAsNestedNumberArrays(t *testing.T) {
	feature := Feature{
		Geometry: &LineString{
			Coordinates: [][2]float64{{1.5, 2}, {3, -4.25}},
		},
	}

	rawJSON, err := feature.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	want := `"geometry":{"type":"LineString","coordinates":[[1.5,2],[3,-4.25]]}`
	if !strings.Contains(rawJSON, want) {
		t.Fatalf("expected JSON containing %s, got %s", want, rawJSON)
	}
}

func TestMultiLineStringCoordinates_AreWrittenAsNestedNumberArrays(t *testing.T) {
	feature := Feature{
		Geometry: &MultiLineString{
			Coordinates: [][][2]float64{
				{{179, 1}, {180, 1.5}},
				{{-180, 1.5}, {-179, 2}},
			},
		},
	}

	rawJSON, err := feature.ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON error: %v", err)
	}
	want := `"geometry":{"type":"MultiLineString","coordinates":[[[179,1],[180,1.5]],[[-180,1.5],[-179,2]]]}`
	if !strings.Contains(rawJSON, want) {
		t.Fatalf("expected JSON containing %s, got %s", want, rawJSON)
	}
}

func TestNullCoordinateListsAndPositions_AreWrittenAsNull(t *testing.T) {
	// LineString with nil Coordinates writes coordinates:null.
	rawLineNull, err := (Feature{Geometry: &LineString{Coordinates: nil}}).ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON(LineString nil) error: %v", err)
	}
	wantLineNull := `{"type":"LineString","coordinates":null}`
	if !strings.Contains(rawLineNull, wantLineNull) {
		t.Fatalf("expected %s in %s", wantLineNull, rawLineNull)
	}

	// Note: In Go, individual positions are [2]float64 value arrays and cannot be nil,
	// so the C# [[1, 2], null!] case is unrepresentable by construction.

	// MultiLineString with a nil segment writes that segment as null.
	rawMultiNullSeg, err := (Feature{
		Geometry: &MultiLineString{
			Coordinates: [][][2]float64{
				{{1, 2}, {3, 4}},
				nil,
			},
		},
	}).ToJSON(false)
	if err != nil {
		t.Fatalf("ToJSON(MultiLineString nil segment) error: %v", err)
	}
	wantMultiNullSeg := `{"type":"MultiLineString","coordinates":[[[1,2],[3,4]],null]}`
	if !strings.Contains(rawMultiNullSeg, wantMultiNullSeg) {
		t.Fatalf("expected %s in %s", wantMultiNullSeg, rawMultiNullSeg)
	}
}

func TestCallerOptions_StillApplyToCoordinates(t *testing.T) {
	// C# tests System.Text.Json JsonNumberHandling.AllowNamedFloatingPointLiterals for double.NaN.
	// Go's encoding/json adheres strictly to RFC 8259 and rejects NaN with *json.UnsupportedValueError.
	feature := Feature{
		Geometry: &LineString{
			Coordinates: [][2]float64{{math.NaN(), 2}, {3, 4}},
		},
	}

	_, err := json.Marshal(feature)
	var unsupported *json.UnsupportedValueError
	if !errors.As(err, &unsupported) {
		t.Fatalf("expected *json.UnsupportedValueError for NaN coordinate, got %T: %v", err, err)
	}
}
