package traderouter

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const b6OSRMBaseURL = "http://127.0.0.1:5000"

func b6NewOSRMRequest() RoadRouteRequest {
	return RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{Longitude: 0, Latitude: 0}, Source: "test"},
		To:       ResolvedLocation{Coordinate: Coordinate{Longitude: 1, Latitude: 1}, Source: "test"},
	}
}

func b6NewOSRMProviderJSON(t *testing.T, body string, status int, profile, dataVersion string) *OSRMRoadRouteProvider {
	t.Helper()
	client := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return mockHTTPResponse(status, body), nil
		}),
	}
	p, err := NewOSRMRoadRouteProvider(client, b6OSRMBaseURL, profile, dataVersion, 10_000)
	if err != nil {
		t.Fatalf("NewOSRMRoadRouteProvider failed: %v", err)
	}
	return p
}

func b6NewOSRMProviderTransport(t *testing.T, fn roundTripFunc) *OSRMRoadRouteProvider {
	t.Helper()
	p, err := NewOSRMRoadRouteProvider(&http.Client{Transport: fn}, b6OSRMBaseURL, "driving", "", 10_000)
	if err != nil {
		t.Fatalf("NewOSRMRoadRouteProvider failed: %v", err)
	}
	return p
}

func TestOSRMProvider_Route_ConnectionFailureIsUnavailable(t *testing.T) {
	provider := b6NewOSRMProviderTransport(t, func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if result.Source != "osrm" {
		t.Fatalf("Source = %q, want %q", result.Source, "osrm")
	}
	if !strings.HasPrefix(result.Message, "OSRM was unavailable:") || !strings.Contains(result.Message, "connection refused") {
		t.Fatalf("Message = %q, want prefix %q containing %q", result.Message, "OSRM was unavailable:", "connection refused")
	}
}

func TestOSRMProvider_Route_HttpClientTimeoutIsUnavailable(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
		Timeout: 100 * time.Millisecond,
	}
	provider, err := NewOSRMRoadRouteProvider(client, b6OSRMBaseURL, "driving", "", 10_000)
	if err != nil {
		t.Fatalf("NewOSRMRoadRouteProvider failed: %v", err)
	}

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if result.Message != "The OSRM request timed out." {
		t.Fatalf("Message = %q, want %q", result.Message, "The OSRM request timed out.")
	}
}

func TestOSRMProvider_Route_CallerCancellationPropagates(t *testing.T) {
	provider := b6NewOSRMProviderTransport(t, func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := provider.Route(ctx, b6NewOSRMRequest())
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation error, got %v", err)
	}
}

func TestOSRMProvider_Route_InvalidJsonIsUnavailable(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, "this is not json", http.StatusOK, "driving", "")

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if !strings.HasPrefix(result.Message, "OSRM returned invalid JSON:") {
		t.Fatalf("Message = %q, want prefix %q", result.Message, "OSRM returned invalid JSON:")
	}
}

func TestOSRMProvider_Route_NullJsonBodyIsUnavailable(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, "null", http.StatusOK, "driving", "")

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteUnavailable {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
	}
	if result.Message != "OSRM returned an empty response." {
		t.Fatalf("Message = %q, want %q", result.Message, "OSRM returned an empty response.")
	}
}

func TestOSRMProvider_Route_NoRouteIsReportedAsNoRoute(t *testing.T) {
	cases := []struct {
		name            string
		json            string
		expectedMessage string
	}{
		{
			name:            "with_message",
			json:            `{"code":"NoRoute","message":"Impossible route between points"}`,
			expectedMessage: "Impossible route between points",
		},
		{
			name:            "default_message",
			json:            `{"code":"NoRoute"}`,
			expectedMessage: "OSRM found no traversable route between the endpoints.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := b6NewOSRMProviderJSON(t, tc.json, http.StatusBadRequest, "driving", "")

			result, err := provider.Route(context.Background(), b6NewOSRMRequest())
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteNoRoute {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteNoRoute)
			}
			if result.Message != tc.expectedMessage {
				t.Fatalf("Message = %q, want %q", result.Message, tc.expectedMessage)
			}
		})
	}
}

func TestOSRMProvider_Route_NoSegmentWithoutMessageUsesDefaultReason(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, `{"code":"NoSegment"}`, http.StatusBadRequest, "driving", "")

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Status != RoadRouteOutsideCoverage {
		t.Fatalf("Status = %v, want %v", result.Status, RoadRouteOutsideCoverage)
	}
	if result.Message != "OSRM could not match an endpoint to its loaded road network." {
		t.Fatalf("Message = %q, want %q", result.Message, "OSRM could not match an endpoint to its loaded road network.")
	}
}

func TestOSRMProvider_Route_ErrorStatusOrCodeIsUnavailable(t *testing.T) {
	cases := []struct {
		name            string
		json            string
		status          int
		expectedMessage string
	}{
		{
			name:            "500_error_code",
			json:            `{"code":"Error"}`,
			status:          http.StatusInternalServerError,
			expectedMessage: "OSRM returned HTTP 500 with code 'Error'.",
		},
		{
			name:            "503_missing_code",
			json:            "{}",
			status:          http.StatusServiceUnavailable,
			expectedMessage: "OSRM returned HTTP 503 with code 'unknown'.",
		},
		{
			name:            "200_invalid_query_message",
			json:            `{"code":"InvalidQuery","message":"Query string malformed"}`,
			status:          http.StatusOK,
			expectedMessage: "Query string malformed",
		},
		{
			name:            "500_ok_code",
			json:            `{"code":"Ok","routes":[]}`,
			status:          http.StatusInternalServerError,
			expectedMessage: "OSRM returned HTTP 500 with code 'Ok'.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := b6NewOSRMProviderJSON(t, tc.json, tc.status, "driving", "")

			result, err := provider.Route(context.Background(), b6NewOSRMRequest())
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteUnavailable {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
			}
			if result.Message != tc.expectedMessage {
				t.Fatalf("Message = %q, want %q", result.Message, tc.expectedMessage)
			}
		})
	}
}

func TestOSRMProvider_Route_UnusableRouteSummaryIsUnavailable(t *testing.T) {
	cases := []string{
		`{"code":"Ok","routes":[]}`,
		`{"code":"Ok"}`,
		`{"code":"Ok","routes":[{"distance":-1,"duration":60}]}`,
		`{"code":"Ok","routes":[{"distance":1000,"duration":-1}]}`,
		`{"code":"Ok","routes":[{"distance":1000,"duration":0}]}`,
	}

	for i, body := range cases {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			provider := b6NewOSRMProviderJSON(t, body, http.StatusOK, "driving", "")

			result, err := provider.Route(context.Background(), b6NewOSRMRequest())
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteUnavailable {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteUnavailable)
			}
			if result.Message != "OSRM returned no usable route summary." {
				t.Fatalf("Message = %q, want %q", result.Message, "OSRM returned no usable route summary.")
			}
		})
	}
}

func TestOSRMProvider_Route_ZeroLengthRouteSucceeds(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, `{"code":"Ok","routes":[{"distance":0,"duration":0}]}`, http.StatusOK, "driving", "")

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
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
	if result.Geometry != nil {
		t.Fatalf("Geometry = %v, want nil", result.Geometry)
	}
}

func TestOSRMProvider_Route_UnusableGeometryIsDroppedButRouteSucceeds(t *testing.T) {
	cases := []string{
		"[[0,0]]",
		"[[0,0],[1]]",
		"[[0,0],[1,95]]",
		"[[0,0],[181,1]]",
	}

	for i, coordinates := range cases {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			body := fmt.Sprintf(`{"code":"Ok","routes":[{"distance":1000,"duration":60,"geometry":{"type":"LineString","coordinates":%s}}]}`, coordinates)
			provider := b6NewOSRMProviderJSON(t, body, http.StatusOK, "driving", "")

			result, err := provider.Route(context.Background(), b6NewOSRMRequest())
			if err != nil {
				t.Fatalf("Route returned unexpected error: %v", err)
			}

			if result.Status != RoadRouteSuccess {
				t.Fatalf("Status = %v, want %v", result.Status, RoadRouteSuccess)
			}
			if result.DistanceKm == nil || *result.DistanceKm != 1.0 {
				t.Fatalf("DistanceKm = %v, want 1.0", result.DistanceKm)
			}
			if result.Geometry != nil {
				t.Fatalf("Geometry = %v, want nil", result.Geometry)
			}
		})
	}
}

func TestOSRMProvider_Route_FailureResultsCarryProfileAndDataVersion(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, `{"code":"NoSegment"}`, http.StatusBadRequest, "truck", "europe-2026-09")

	result, err := provider.Route(context.Background(), b6NewOSRMRequest())
	if err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if result.Profile != "truck" {
		t.Fatalf("Profile = %q, want %q", result.Profile, "truck")
	}
	if result.DataVersion != "europe-2026-09" {
		t.Fatalf("DataVersion = %q, want %q", result.DataVersion, "europe-2026-09")
	}
}

func TestOSRMProvider_Route_BuildsUriFromBasePathTrimmedProfileAndSnapRadius(t *testing.T) {
	var requested *url.URL
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			requested = r.URL
			return mockHTTPResponse(http.StatusBadRequest, `{"code":"NoSegment"}`), nil
		}),
	}
	provider, err := NewOSRMRoadRouteProvider(client, "http://127.0.0.1:5000/osrm", " truck ", "", 250)
	if err != nil {
		t.Fatalf("NewOSRMRoadRouteProvider failed: %v", err)
	}

	if _, err := provider.Route(context.Background(), b6NewOSRMRequest()); err != nil {
		t.Fatalf("Route returned unexpected error: %v", err)
	}

	if requested == nil {
		t.Fatalf("expected HTTP request to be sent")
	}
	if requested.Path != "/osrm/route/v1/truck/0,0;1,1" {
		t.Fatalf("Path = %q, want %q", requested.Path, "/osrm/route/v1/truck/0,0;1,1")
	}
	if !strings.HasSuffix("?"+requested.RawQuery, "&radiuses=250;250") {
		t.Fatalf("RawQuery = %q, expected to end with %q", requested.RawQuery, "&radiuses=250;250")
	}
}

func TestOSRMProvider_Route_RejectsSequenceBelowOne(t *testing.T) {
	provider := b6NewOSRMProviderJSON(t, "{}", http.StatusOK, "driving", "")
	req := b6NewOSRMRequest()
	req.Sequence = 0

	_, err := provider.Route(context.Background(), req)
	assertErrIs(t, err, ErrOutOfRange, "")
}

func TestOSRMProvider_Route_RejectsInvalidEndpointBeforeCallingOsrm(t *testing.T) {
	called := false
	provider := b6NewOSRMProviderTransport(t, func(*http.Request) (*http.Response, error) {
		called = true
		return mockHTTPResponse(http.StatusOK, "{}"), nil
	})
	req := RoadRouteRequest{
		Sequence: 1,
		From:     ResolvedLocation{Coordinate: Coordinate{Longitude: 0, Latitude: 91}, Source: "test"},
		To:       ResolvedLocation{Coordinate: Coordinate{Longitude: 1, Latitude: 1}, Source: "test"},
	}

	_, err := provider.Route(context.Background(), req)
	assertErrIs(t, err, ErrInvalidArgument, "Latitude")
	if called {
		t.Fatalf("expected OSRM HTTP transport not to be called for invalid endpoint")
	}
}

func TestOSRMProvider_Constructor_RejectsUnusableBaseUri(t *testing.T) {
	cases := []struct {
		uri             string
		expectedMessage string
	}{
		{"osrm/v1", "must be absolute"},
		{"http://127.0.0.1:5000/?profile=car", "query string or fragment"},
		{"http://127.0.0.1:5000/#section", "query string or fragment"},
	}

	client := &http.Client{}
	for _, tc := range cases {
		t.Run(tc.uri, func(t *testing.T) {
			_, err := NewOSRMRoadRouteProvider(client, tc.uri, "driving", "", 10_000)
			assertErrIs(t, err, ErrInvalidArgument, tc.expectedMessage)
		})
	}
}

func TestOSRMProvider_Constructor_RejectsBlankProfile(t *testing.T) {
	cases := []string{"", "   "}
	client := &http.Client{}
	for i, profile := range cases {
		t.Run(fmt.Sprintf("blank_%d", i), func(t *testing.T) {
			_, err := NewOSRMRoadRouteProvider(client, b6OSRMBaseURL, profile, "", 10_000)
			assertErrIs(t, err, ErrInvalidArgument, "profile cannot be blank")
		})
	}
}

func TestOSRMProvider_Constructor_RejectsInvalidSnapDistance(t *testing.T) {
	distances := []float64{
		0.0,
		-1.0,
		math.NaN(),
		math.Inf(1),
	}
	client := &http.Client{}
	for _, snapDistance := range distances {
		t.Run(fmt.Sprintf("%v", snapDistance), func(t *testing.T) {
			_, err := NewOSRMRoadRouteProvider(client, b6OSRMBaseURL, "driving", "", snapDistance)
			assertErrIs(t, err, ErrOutOfRange, "snap distance")
		})
	}
}

func TestOSRMProvider_Constructor_RejectsNullArguments(t *testing.T) {
	client := &http.Client{}

	_, err := NewOSRMRoadRouteProvider(nil, b6OSRMBaseURL, "driving", "", 10_000)
	assertErrIs(t, err, ErrInvalidArgument, "")

	_, err = NewOSRMRoadRouteProvider(client, "", "driving", "", 10_000)
	assertErrIs(t, err, ErrInvalidArgument, "")
}
