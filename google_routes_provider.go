package traderouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

const (
	// DefaultGoogleRoutesBaseURL is the base URL of the public Google Routes API.
	DefaultGoogleRoutesBaseURL = "https://routes.googleapis.com/"
	googleRoutesSourceName     = "google-routes"
	googleRoutesFieldMask      = "routes.distanceMeters,routes.duration,routes.polyline.geoJsonLinestring"
)

// GoogleRoutesRoadRouteProvider routes road legs through the Google Maps Platform Routes API.
type GoogleRoutesRoadRouteProvider struct {
	httpClient       *http.Client
	apiKey           string
	requestURL       string
	travelMode       string
	maxSnapDistanceM float64
}

// NewGoogleRoutesRoadRouteProvider validates configuration and constructs a Google Routes provider.
// An empty baseURL defaults to DefaultGoogleRoutesBaseURL.
func NewGoogleRoutesRoadRouteProvider(
	httpClient *http.Client,
	apiKey string,
	travelMode string,
	maxSnapDistanceMeters float64,
	baseURL string,
) (*GoogleRoutesRoadRouteProvider, error) {
	if httpClient == nil {
		return nil, argErrorf("httpClient cannot be nil")
	}
	trimmedKey := strings.TrimSpace(apiKey)
	if trimmedKey == "" {
		return nil, argErrorf("The Google Maps API key cannot be blank.")
	}
	trimmedMode := strings.ToUpper(strings.TrimSpace(travelMode))
	if trimmedMode == "" {
		return nil, argErrorf("The Google Routes travel mode cannot be blank.")
	}
	if math.IsNaN(maxSnapDistanceMeters) || math.IsInf(maxSnapDistanceMeters, 0) || maxSnapDistanceMeters <= 0.0 {
		return nil, rangeErrorf("maxSnapDistanceMeters", "The maximum Google Routes snap distance must be finite and positive.")
	}
	if baseURL == "" {
		baseURL = DefaultGoogleRoutesBaseURL
	}
	parsed, err := validateHTTPBaseURL(baseURL, "Google Routes")
	if err != nil {
		return nil, err
	}
	normBase := parsed.String()
	if !strings.HasSuffix(normBase, "/") {
		normBase += "/"
	}
	return &GoogleRoutesRoadRouteProvider{
		httpClient:       httpClient,
		apiKey:           trimmedKey,
		requestURL:       normBase + "directions/v2:computeRoutes",
		travelMode:       trimmedMode,
		maxSnapDistanceM: maxSnapDistanceMeters,
	}, nil
}

// Route calls Google Routes computeRoutes for req. Returns ctx.Err() on caller cancellation.
func (p *GoogleRoutesRoadRouteProvider) Route(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Sequence < 1 {
		return nil, rangeErrorf("Sequence", "Road leg sequence must be at least one: %d", req.Sequence)
	}
	if err := req.From.Coordinate.Validate(); err != nil {
		return nil, err
	}
	if err := req.To.Coordinate.Validate(); err != nil {
		return nil, err
	}
	from := normalizeLonForProvider(req.From.Coordinate)
	to := normalizeLonForProvider(req.To.Coordinate)

	reqBody, err := json.Marshal(computeRoutesRequest{
		Origin:           makeGoogleWaypoint(from),
		Destination:      makeGoogleWaypoint(to),
		TravelMode:       p.travelMode,
		PolylineQuality:  "HIGH_QUALITY",
		PolylineEncoding: "GEO_JSON_LINESTRING",
	})
	if err != nil {
		return p.unavailable(fmt.Sprintf("Google Routes was unavailable: %v", err)), nil
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.requestURL, bytes.NewReader(reqBody))
	if err != nil {
		return p.unavailable(fmt.Sprintf("Google Routes was unavailable: %v", withoutURL(err))), nil
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Goog-Api-Key", p.apiKey)
	httpReq.Header.Set("X-Goog-FieldMask", googleRoutesFieldMask)

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTimeoutErr(err) {
			return p.unavailable("The Google Routes request timed out."), nil
		}
		return p.unavailable(fmt.Sprintf("Google Routes was unavailable: %v", withoutURL(err))), nil
	}
	defer resp.Body.Close()

	body, err := readProviderBody(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTimeoutErr(err) {
			return p.unavailable("The Google Routes request timed out."), nil
		}
		return p.unavailable(fmt.Sprintf("Google Routes was unavailable: %v", err)), nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return p.unavailable(formatGoogleError(resp.StatusCode, body)), nil
	}

	var payload *computeRoutesResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return p.unavailable(fmt.Sprintf("Google Routes returned invalid JSON: %v", err)), nil
	}
	if payload == nil {
		return p.unavailable("Google Routes returned an empty response."), nil
	}
	if len(payload.Routes) == 0 {
		return p.failure(RoadRouteNoRoute, "Google Routes found no route between the endpoints."), nil
	}

	route := payload.Routes[0]
	// Protobuf JSON omits zero values.
	distanceMeters := 0.0
	if route.DistanceMeters != nil {
		distanceMeters = *route.DistanceMeters
	}
	var durationSeconds float64
	durationOK := true
	if route.Duration != nil {
		durationSeconds, durationOK = parseGoogleDuration(*route.Duration)
	}
	if math.IsNaN(distanceMeters) || math.IsInf(distanceMeters, 0) || distanceMeters < 0.0 ||
		!durationOK || durationSeconds < 0.0 ||
		(distanceMeters > 0.0 && durationSeconds <= 0.0) {
		return p.unavailable("Google Routes returned no usable route summary."), nil
	}

	var geom []Coordinate
	if route.Polyline != nil && route.Polyline.GeoJSONLineString != nil {
		geom = readProviderGeometry(route.Polyline.GeoJSONLineString.Coordinates)
	}
	if geom == nil {
		return p.unavailable("Google Routes returned no usable route geometry."), nil
	}

	startGapM := distanceKmUnchecked(from, geom[0]) * 1000.0
	endGapM := distanceKmUnchecked(to, geom[len(geom)-1]) * 1000.0
	maxGap := startGapM
	if endGapM > maxGap {
		maxGap = endGapM
	}
	if maxGap > p.maxSnapDistanceM {
		return p.failure(
			RoadRouteOutsideCoverage,
			fmt.Sprintf("Google Routes snapped an endpoint %.0f m away, beyond the %s m limit.",
				roundAwayFromZero(maxGap, 0), formatCoordFloat(p.maxSnapDistanceM)),
		), nil
	}

	return &RoadRouteResult{
		Status:        RoadRouteSuccess,
		DistanceKm:    ptr(distanceMeters / 1000.0),
		DurationHours: ptr(durationSeconds / 3600.0),
		Geometry:      geom,
		Source:        googleRoutesSourceName,
		Profile:       p.travelMode,
	}, nil
}

func (p *GoogleRoutesRoadRouteProvider) failure(status RoadRouteStatus, message string) *RoadRouteResult {
	return &RoadRouteResult{
		Status:  status,
		Source:  googleRoutesSourceName,
		Profile: p.travelMode,
		Message: message,
	}
}

func (p *GoogleRoutesRoadRouteProvider) unavailable(message string) *RoadRouteResult {
	return p.failure(RoadRouteUnavailable, message)
}

func formatGoogleError(statusCode int, body []byte) string {
	prefix := fmt.Sprintf("Google Routes returned HTTP %d", statusCode)
	var errResp googleErrorResponse
	if err := json.Unmarshal(body, &errResp); err != nil || errResp.Error == nil {
		return prefix + "."
	}
	status := ""
	if strings.TrimSpace(errResp.Error.Status) != "" {
		status = " " + errResp.Error.Status
	}
	detail := ""
	if strings.TrimSpace(errResp.Error.Message) != "" {
		detail = ": " + errResp.Error.Message
	}
	return prefix + status + detail
}

func parseGoogleDuration(value string) (float64, bool) {
	if !strings.HasSuffix(value, "s") {
		return 0, false
	}
	raw := value[:len(value)-1]
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !((c >= '0' && c <= '9') || c == '.') {
			return 0, false
		}
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func makeGoogleWaypoint(c Coordinate) googleWaypoint {
	return googleWaypoint{
		Location: googleLocation{
			LatLng: googleLatLng{Latitude: c.Latitude, Longitude: c.Longitude},
		},
	}
}

type computeRoutesRequest struct {
	Origin           googleWaypoint `json:"origin"`
	Destination      googleWaypoint `json:"destination"`
	TravelMode       string         `json:"travelMode"`
	PolylineQuality  string         `json:"polylineQuality"`
	PolylineEncoding string         `json:"polylineEncoding"`
}

type googleWaypoint struct {
	Location googleLocation `json:"location"`
}

type googleLocation struct {
	LatLng googleLatLng `json:"latLng"`
}

type googleLatLng struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type computeRoutesResponse struct {
	Routes []googleRoute `json:"routes"`
}

type googleRoute struct {
	DistanceMeters *float64        `json:"distanceMeters"`
	Duration       *string         `json:"duration"`
	Polyline       *googlePolyline `json:"polyline"`
}

type googlePolyline struct {
	GeoJSONLineString *googleLineString `json:"geoJsonLinestring"`
}

type googleLineString struct {
	Coordinates [][]float64 `json:"coordinates"`
}

type googleErrorResponse struct {
	Error *googleError `json:"error"`
}

type googleError struct {
	Message string `json:"message"`
	Status  string `json:"status"`
}
