package traderouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	b6GoogleAPIKey = "test-key-not-real"
	b6GoogleLine   = `{"type":"LineString","coordinates":[[0,0],[0.5,0.5],[1,1]]}`
)

func b6NewGoogleRequest(from, to *Coordinate) RoadRouteRequest {
	f := Coordinate{Longitude: 0, Latitude: 0}
	if from != nil {
		f = *from
	}
	dst := Coordinate{Longitude: 1, Latitude: 1}
	if to != nil {
		dst = *to
	}
	return RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: f, Source: "test"},
		To:       ResolvedLocation{Coordinate: dst, Source: "test"},
	}
}

func b6NewGoogleProviderJSON(t *testing.T, body string, status int, maxSnapDistanceMeters float64) *GoogleRoutesRoadRouteProvider {
	t.Helper()
	client := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return mockHTTPResponse(status, body), nil
		}),
	}
	p, err := NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, "DRIVE", maxSnapDistanceMeters, "")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider failed: %v", err)
	}
	return p
}

func b6NewGoogleProviderTransport(t *testing.T, fn roundTripFunc) *GoogleRoutesRoadRouteProvider {
	t.Helper()
	p, err := NewGoogleRoutesRoadRouteProvider(&http.Client{Transport: fn}, b6GoogleAPIKey, "DRIVE", 10_000, "")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider failed: %v", err)
	}
	return p
}

func TestGoogleRoutesProvider_Route_SuccessMapsDistanceDurationAndGeometry(t *testing.T) {
	body := fmt.Sprintf(`{"routes":[{"distanceMeters":157000,"duration":"7200s","polyline":{"geoJsonLinestring":%s}}]}`, b6GoogleLine)
	provider := b6NewGoogleProviderJSON(t, body, http.StatusOK, 10_000)

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteSuccess {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteSuccess)
	}
	if result.DistanceKm == nil || *result.DistanceKm != 157.0 {
		t.Fatalf("DistanceKm = %v, want 157.0", result.DistanceKm)
	}
	if result.DurationHours == nil || *result.DurationHours != 2.0 {
		t.Fatalf("DurationHours = %v, want 2.0", result.DurationHours)
	}
	wantGeom := []Coordinate{
		{Longitude: 0, Latitude: 0},
		{Longitude: 0.5, Latitude: 0.5},
		{Longitude: 1, Latitude: 1},
	}
	if !reflect.DeepEqual(result.Geometry, wantGeom) {
		t.Fatalf("Geometry = %+v, want %+v", result.Geometry, wantGeom)
	}
	if result.Source != "google-routes" {
		t.Fatalf("Source = %q, want %q", result.Source, "google-routes")
	}
	if result.Profile != "DRIVE" {
		t.Fatalf("Profile = %q, want %q", result.Profile, "DRIVE")
	}
	if result.DataVersion != "" {
		t.Fatalf("DataVersion = %q, want empty", result.DataVersion)
	}
}

func TestGoogleRoutesProvider_Route_SendsKeyFieldMaskAndRequestBody(t *testing.T) {
	var sent *http.Request
	var bodyBytes []byte
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			sent = r
			var err error
			bodyBytes, err = io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			return mockHTTPResponse(http.StatusOK, "{}"), nil
		}),
	}
	provider, err := NewGoogleRoutesRoadRouteProvider(client, " "+b6GoogleAPIKey+" ", " drive ", 10_000, "")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider failed: %v", err)
	}

	from := Coordinate{Longitude: 181, Latitude: 10}
	if _, err := provider.Route(context.Background(), b6NewGoogleRequest(&from, nil)); err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if sent == nil {
		t.Fatalf("expected HTTP request to be sent")
	}
	if sent.Method != http.MethodPost {
		t.Fatalf("Method = %q, want %q", sent.Method, http.MethodPost)
	}
	if sent.URL.String() != "https://routes.googleapis.com/directions/v2:computeRoutes" {
		t.Fatalf("URL = %q, want %q", sent.URL.String(), "https://routes.googleapis.com/directions/v2:computeRoutes")
	}
	if got := sent.Header.Values("X-Goog-Api-Key"); !reflect.DeepEqual(got, []string{b6GoogleAPIKey}) {
		t.Fatalf("X-Goog-Api-Key = %v, want [%s]", got, b6GoogleAPIKey)
	}
	wantMask := []string{"routes.distanceMeters,routes.duration,routes.polyline.geoJsonLinestring"}
	if got := sent.Header.Values("X-Goog-FieldMask"); !reflect.DeepEqual(got, wantMask) {
		t.Fatalf("X-Goog-FieldMask = %v, want %v", got, wantMask)
	}

	var root map[string]any
	if err := json.Unmarshal(bodyBytes, &root); err != nil {
		t.Fatalf("failed to parse request JSON: %v", err)
	}
	if root["travelMode"] != "DRIVE" {
		t.Fatalf("travelMode = %v, want DRIVE", root["travelMode"])
	}
	if root["polylineEncoding"] != "GEO_JSON_LINESTRING" {
		t.Fatalf("polylineEncoding = %v, want GEO_JSON_LINESTRING", root["polylineEncoding"])
	}
	if root["polylineQuality"] != "HIGH_QUALITY" {
		t.Fatalf("polylineQuality = %v, want HIGH_QUALITY", root["polylineQuality"])
	}
	if _, exists := root["routingPreference"]; exists {
		t.Fatalf("routingPreference should be omitted (traffic-aware routing is billed at the Pro SKU)")
	}
	originLatLng := root["origin"].(map[string]any)["location"].(map[string]any)["latLng"].(map[string]any)
	if originLatLng["latitude"].(float64) != 10 {
		t.Fatalf("origin.latitude = %v, want 10", originLatLng["latitude"])
	}
	if originLatLng["longitude"].(float64) != -179 {
		t.Fatalf("origin.longitude = %v, want -179", originLatLng["longitude"])
	}
	destLatLng := root["destination"].(map[string]any)["location"].(map[string]any)["latLng"].(map[string]any)
	if destLatLng["longitude"].(float64) != 1 {
		t.Fatalf("destination.longitude = %v, want 1", destLatLng["longitude"])
	}
}

func TestGoogleRoutesProvider_Route_BuildsUriFromCustomBasePath(t *testing.T) {
	var requested *url.URL
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			requested = r.URL
			return mockHTTPResponse(http.StatusOK, "{}"), nil
		}),
	}
	provider, err := NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, "DRIVE", 10_000, "https://proxy.example/google")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider failed: %v", err)
	}

	if _, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil)); err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if requested == nil || requested.String() != "https://proxy.example/google/directions/v2:computeRoutes" {
		t.Fatalf("requested URL = %v, want %q", requested, "https://proxy.example/google/directions/v2:computeRoutes")
	}
}

func TestGoogleRoutesProvider_Route_NoRoutesIsNoRoute(t *testing.T) {
	cases := []string{
		"{}",
		`{"routes":[]}`,
	}
	for i, body := range cases {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			provider := b6NewGoogleProviderJSON(t, body, http.StatusOK, 10_000)

			result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteNoRoute {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteNoRoute)
			}
			if result.Message != "Google Routes found no route between the endpoints." {
				t.Fatalf("Message = %q, want %q", result.Message, "Google Routes found no route between the endpoints.")
			}
		})
	}
}

func TestGoogleRoutesProvider_Route_ZeroLengthRouteWithOmittedFieldsSucceeds(t *testing.T) {
	provider := b6NewGoogleProviderJSON(
		t,
		`{"routes":[{"polyline":{"geoJsonLinestring":{"type":"LineString","coordinates":[[0,0],[0,0]]}}}]}`,
		http.StatusOK,
		10_000,
	)

	to := Coordinate{Longitude: 0, Latitude: 0}
	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, &to))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteSuccess {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteSuccess)
	}
	if result.DistanceKm == nil || *result.DistanceKm != 0.0 {
		t.Fatalf("DistanceKm = %v, want 0.0", result.DistanceKm)
	}
	if result.DurationHours == nil || *result.DurationHours != 0.0 {
		t.Fatalf("DurationHours = %v, want 0.0", result.DurationHours)
	}
}

func TestGoogleRoutesProvider_Route_HttpErrorIsUnavailableWithoutLeakingKey(t *testing.T) {
	cases := []struct {
		name            string
		status          int
		body            string
		expectedMessage string
	}{
		{
			name:            "403_permission_denied",
			status:          http.StatusForbidden,
			body:            `{"error":{"code":403,"message":"Routes API has not been used in project 1.","status":"PERMISSION_DENIED"}}`,
			expectedMessage: "Google Routes returned HTTP 403 PERMISSION_DENIED: Routes API has not been used in project 1.",
		},
		{
			name:            "429_resource_exhausted",
			status:          http.StatusTooManyRequests,
			body:            `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED"}}`,
			expectedMessage: "Google Routes returned HTTP 429 RESOURCE_EXHAUSTED",
		},
		{
			name:            "502_html",
			status:          http.StatusBadGateway,
			body:            "<html>bad gateway</html>",
			expectedMessage: "Google Routes returned HTTP 502.",
		},
		{
			name:            "500_empty_object",
			status:          http.StatusInternalServerError,
			body:            "{}",
			expectedMessage: "Google Routes returned HTTP 500.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := b6NewGoogleProviderJSON(t, tc.body, tc.status, 10_000)

			result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteUnavailable {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
			}
			if result.Message != tc.expectedMessage {
				t.Fatalf("Message = %q, want %q", result.Message, tc.expectedMessage)
			}
			if strings.Contains(result.Message, b6GoogleAPIKey) {
				t.Fatalf("Message leaked API key: %q", result.Message)
			}
		})
	}
}

func TestGoogleRoutesProvider_Route_ConnectionFailureIsUnavailable(t *testing.T) {
	provider := b6NewGoogleProviderTransport(t, func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if !strings.HasPrefix(result.Message, "Google Routes was unavailable:") || !strings.Contains(result.Message, "connection refused") {
		t.Fatalf("Message = %q, want prefix %q containing %q", result.Message, "Google Routes was unavailable:", "connection refused")
	}
}

func TestGoogleRoutesProvider_Route_HttpClientTimeoutIsUnavailable(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
		Timeout: 100 * time.Millisecond,
	}
	provider, err := NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, "DRIVE", 10_000, "")
	if err != nil {
		t.Fatalf("NewGoogleRoutesRoadRouteProvider failed: %v", err)
	}

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if result.Message != "The Google Routes request timed out." {
		t.Fatalf("Message = %q, want %q", result.Message, "The Google Routes request timed out.")
	}
}

func TestGoogleRoutesProvider_Route_CallerCancellationPropagates(t *testing.T) {
	provider := b6NewGoogleProviderTransport(t, func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := provider.Route(ctx, b6NewGoogleRequest(nil, nil))
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation error, got %v", err)
	}
}

func TestGoogleRoutesProvider_Route_InvalidJsonIsUnavailable(t *testing.T) {
	provider := b6NewGoogleProviderJSON(t, "this is not json", http.StatusOK, 10_000)

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if !strings.HasPrefix(result.Message, "Google Routes returned invalid JSON:") {
		t.Fatalf("Message = %q, want prefix %q", result.Message, "Google Routes returned invalid JSON:")
	}
}

func TestGoogleRoutesProvider_Route_NullJsonBodyIsUnavailable(t *testing.T) {
	provider := b6NewGoogleProviderJSON(t, "null", http.StatusOK, 10_000)

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if result.Message != "Google Routes returned an empty response." {
		t.Fatalf("Message = %q, want %q", result.Message, "Google Routes returned an empty response.")
	}
}

func TestGoogleRoutesProvider_Route_UnusableRouteSummaryIsUnavailable(t *testing.T) {
	summaries := []string{
		`"distanceMeters":-1,"duration":"60s"`,
		`"distanceMeters":1000,"duration":"-1s"`,
		`"distanceMeters":1000,"duration":"60"`,
		`"distanceMeters":1000,"duration":"0s"`,
		`"distanceMeters":1000`,
	}

	for i, summary := range summaries {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			body := fmt.Sprintf(`{"routes":[{%s,"polyline":{"geoJsonLinestring":%s}}]}`, summary, b6GoogleLine)
			provider := b6NewGoogleProviderJSON(t, body, http.StatusOK, 10_000)

			result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteUnavailable {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
			}
			if result.Message != "Google Routes returned no usable route summary." {
				t.Fatalf("Message = %q, want %q", result.Message, "Google Routes returned no usable route summary.")
			}
		})
	}
}

func TestGoogleRoutesProvider_Route_MissingOrUnusableGeometryIsUnavailable(t *testing.T) {
	routes := []string{
		`{"distanceMeters":1000,"duration":"60s"}`,
		`{"distanceMeters":1000,"duration":"60s","polyline":{"geoJsonLinestring":{"type":"LineString","coordinates":[[0,0]]}}}`,
		`{"distanceMeters":1000,"duration":"60s","polyline":{"geoJsonLinestring":{"type":"LineString","coordinates":[[0,0],[1,95]]}}}`,
	}

	for i, route := range routes {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			body := fmt.Sprintf(`{"routes":[%s]}`, route)
			provider := b6NewGoogleProviderJSON(t, body, http.StatusOK, 10_000)

			result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteUnavailable {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
			}
			if result.Message != "Google Routes returned no usable route geometry." {
				t.Fatalf("Message = %q, want %q", result.Message, "Google Routes returned no usable route geometry.")
			}
		})
	}
}

func TestGoogleRoutesProvider_Route_EndpointSnappedBeyondLimitIsOutsideCoverage(t *testing.T) {
	provider := b6NewGoogleProviderJSON(
		t,
		`{"routes":[{"distanceMeters":1000,"duration":"60s","polyline":{"geoJsonLinestring":{"type":"LineString","coordinates":[[0,0],[1,1.1]]}}}]}`,
		http.StatusOK,
		5_000,
	)

	result, err := provider.Route(context.Background(), b6NewGoogleRequest(nil, nil))
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteOutsideCoverage {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteOutsideCoverage)
	}
	if !strings.HasPrefix(result.Message, "Google Routes snapped an endpoint 11") ||
		!strings.HasSuffix(result.Message, "beyond the 5000 m limit.") {
		t.Fatalf("Message = %q, want prefix %q and suffix %q",
			result.Message, "Google Routes snapped an endpoint 11", "beyond the 5000 m limit.")
	}
}

func TestGoogleRoutesProvider_Route_RejectsSequenceBelowOne(t *testing.T) {
	provider := b6NewGoogleProviderJSON(t, "{}", http.StatusOK, 10_000)
	req := b6NewGoogleRequest(nil, nil)
	req.Sequence = 0

	_, err := provider.Route(context.Background(), req)
	assertErrIs(t, err, ErrOutOfRange, "")
}

func TestGoogleRoutesProvider_Route_RejectsInvalidEndpointBeforeCallingGoogle(t *testing.T) {
	called := false
	provider := b6NewGoogleProviderTransport(t, func(*http.Request) (*http.Response, error) {
		called = true
		return mockHTTPResponse(http.StatusOK, "{}"), nil
	})

	from := Coordinate{Longitude: 0, Latitude: 91}
	_, err := provider.Route(context.Background(), b6NewGoogleRequest(&from, nil))
	assertErrIs(t, err, ErrInvalidArgument, "Latitude")
	if called {
		t.Fatalf("expected Google Routes HTTP transport not to be called for invalid endpoint")
	}
}

func TestGoogleRoutesProvider_Constructor_RejectsBlankApiKeyOrTravelMode(t *testing.T) {
	values := []string{"", "   "}
	client := &http.Client{}
	for i, value := range values {
		t.Run(fmt.Sprintf("blank_%d", i), func(t *testing.T) {
			_, err := NewGoogleRoutesRoadRouteProvider(client, value, "DRIVE", 10_000, "")
			assertErrIs(t, err, ErrInvalidArgument, "API key cannot be blank")

			_, err = NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, value, 10_000, "")
			assertErrIs(t, err, ErrInvalidArgument, "travel mode cannot be blank")
		})
	}
}

func TestGoogleRoutesProvider_Constructor_RejectsUnusableBaseUri(t *testing.T) {
	cases := []struct {
		uri             string
		expectedMessage string
	}{
		{"routes/v2", "must be absolute"},
		{"ftp://routes.example/", "HTTP or HTTPS"},
		{"https://routes.example/?key=1", "query string or fragment"},
	}

	client := &http.Client{}
	for _, tc := range cases {
		t.Run(tc.uri, func(t *testing.T) {
			_, err := NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, "DRIVE", 10_000, tc.uri)
			assertErrIs(t, err, ErrInvalidArgument, tc.expectedMessage)
		})
	}
}

func TestGoogleRoutesProvider_Constructor_RejectsInvalidSnapDistance(t *testing.T) {
	distances := []float64{
		0.0,
		-1.0,
		math.NaN(),
		math.Inf(1),
	}
	client := &http.Client{}
	for _, snapDistance := range distances {
		t.Run(fmt.Sprintf("%v", snapDistance), func(t *testing.T) {
			_, err := NewGoogleRoutesRoadRouteProvider(client, b6GoogleAPIKey, "DRIVE", snapDistance, "")
			assertErrIs(t, err, ErrOutOfRange, "snap distance")
		})
	}
}

func TestGoogleRoutesProvider_Constructor_RejectsNullArguments(t *testing.T) {
	client := &http.Client{}

	_, err := NewGoogleRoutesRoadRouteProvider(nil, b6GoogleAPIKey, "DRIVE", 10_000, "")
	assertErrIs(t, err, ErrInvalidArgument, "")

	_, err = NewGoogleRoutesRoadRouteProvider(client, "", "DRIVE", 10_000, "")
	assertErrIs(t, err, ErrInvalidArgument, "")
}

func TestGoogleRoutesProvider_CalculateMovement_UsesGoogleRouteForRoadLeg(t *testing.T) {
	body := fmt.Sprintf(`{"routes":[{"distanceMeters":157000,"duration":"7200s","polyline":{"geoJsonLinestring":%s}}]}`, b6GoogleLine)
	provider := b6NewGoogleProviderJSON(t, body, http.StatusOK, 10_000)
	req := NewMovementRequest(&MovementLeg{
		From: LocationFromCoordinate(Coordinate{Longitude: 0, Latitude: 0}, ""),
		To:   LocationFromCoordinate(Coordinate{Longitude: 1, Latitude: 1}, ""),
		Mode: ModeRoad,
	})
	req.RoadRouteProvider = provider
	req.RoadRoutingMode = RoadRoutingRequireNetwork

	movement, err := DefaultEngine().CalculateMovementContext(context.Background(), req)
	if err != nil {
		t.Fatalf("CalculateMovementContext failed: %v", err)
	}

	if movement.Legs[0].Length() != 157.0 {
		t.Fatalf("Length = %v, want 157.0", movement.Legs[0].Length())
	}
	if movement.Legs[0].Feature.Properties.DistanceSource == nil || *movement.Legs[0].Feature.Properties.DistanceSource != "google-routes" {
		t.Fatalf("DistanceSource = %v, want %q", movement.Legs[0].Feature.Properties.DistanceSource, "google-routes")
	}
	if movement.Legs[0].Feature.Properties.DistanceBasis == nil || *movement.Legs[0].Feature.Properties.DistanceBasis != "road_network" {
		t.Fatalf("DistanceBasis = %v, want %q", movement.Legs[0].Feature.Properties.DistanceBasis, "road_network")
	}
}
