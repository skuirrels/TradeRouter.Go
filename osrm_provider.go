package traderouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// OSRMRoadRouteProvider routes road legs through an OSRM HTTP service.
type OSRMRoadRouteProvider struct {
	httpClient        *http.Client
	baseURL           string
	profile           string
	dataVersion       string
	maxSnapDistanceM  float64
	radiusesQueryPart string
}

// NewOSRMRoadRouteProvider validates configuration and constructs an OSRM provider.
// Callers own httpClient. Typical defaults are profile "driving" and maxSnapDistanceMeters 10000.
func NewOSRMRoadRouteProvider(
	httpClient *http.Client,
	baseURL string,
	profile string,
	dataVersion string,
	maxSnapDistanceMeters float64,
) (*OSRMRoadRouteProvider, error) {
	if httpClient == nil {
		return nil, argErrorf("httpClient cannot be nil")
	}
	parsed, err := validateHTTPBaseURL(baseURL, "OSRM")
	if err != nil {
		return nil, err
	}
	trimmedProfile := strings.TrimSpace(profile)
	if trimmedProfile == "" {
		return nil, argErrorf("The OSRM profile cannot be blank.")
	}
	if math.IsNaN(maxSnapDistanceMeters) || math.IsInf(maxSnapDistanceMeters, 0) || maxSnapDistanceMeters <= 0.0 {
		return nil, rangeErrorf("maxSnapDistanceMeters", "The maximum OSRM snap distance must be finite and positive.")
	}
	normBase := parsed.String()
	if !strings.HasSuffix(normBase, "/") {
		normBase += "/"
	}
	radiusStr := formatCoordFloat(maxSnapDistanceMeters)
	return &OSRMRoadRouteProvider{
		httpClient:        httpClient,
		baseURL:           normBase,
		profile:           trimmedProfile,
		dataVersion:       strings.TrimSpace(dataVersion),
		maxSnapDistanceM:  maxSnapDistanceMeters,
		radiusesQueryPart: radiusStr + ";" + radiusStr,
	}, nil
}

// Route asks OSRM to route req. Returns ctx.Err() on caller cancellation.
func (p *OSRMRoadRouteProvider) Route(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error) {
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
	coords := formatCoordFloat(from.Longitude) + "," + formatCoordFloat(from.Latitude) + ";" +
		formatCoordFloat(to.Longitude) + "," + formatCoordFloat(to.Latitude)
	fullURL := fmt.Sprintf("%sroute/v1/%s/%s?overview=full&geometries=geojson&steps=false&radiuses=%s",
		p.baseURL, url.PathEscape(p.profile), coords, p.radiusesQueryPart)

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return p.unavailable(fmt.Sprintf("OSRM was unavailable: %v", withoutURL(err))), nil
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTimeoutErr(err) {
			return p.unavailable("The OSRM request timed out."), nil
		}
		return p.unavailable(fmt.Sprintf("OSRM was unavailable: %v", withoutURL(err))), nil
	}
	defer resp.Body.Close()

	body, err := readProviderBody(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTimeoutErr(err) {
			return p.unavailable("The OSRM request timed out."), nil
		}
		return p.unavailable(fmt.Sprintf("OSRM was unavailable: %v", err)), nil
	}

	var payload *osrmResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return p.unavailable(fmt.Sprintf("OSRM returned HTTP %d without a JSON body.", resp.StatusCode)), nil
		}
		return p.unavailable(fmt.Sprintf("OSRM returned invalid JSON: %v", err)), nil
	}
	if payload == nil {
		return p.unavailable("OSRM returned an empty response."), nil
	}

	if strings.EqualFold(payload.Code, "NoSegment") {
		msg := payload.Message
		if msg == "" {
			msg = "OSRM could not match an endpoint to its loaded road network."
		}
		return p.failure(RoadRouteOutsideCoverage, msg), nil
	}
	if strings.EqualFold(payload.Code, "NoRoute") {
		msg := payload.Message
		if msg == "" {
			msg = "OSRM found no traversable route between the endpoints."
		}
		return p.failure(RoadRouteNoRoute, msg), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !strings.EqualFold(payload.Code, "Ok") {
		msg := payload.Message
		if msg == "" {
			code := payload.Code
			if code == "" {
				code = "unknown"
			}
			msg = fmt.Sprintf("OSRM returned HTTP %d with code '%s'.", resp.StatusCode, code)
		}
		return p.unavailable(msg), nil
	}

	if len(payload.Routes) == 0 {
		return p.unavailable("OSRM returned no usable route summary."), nil
	}
	route := payload.Routes[0]
	if route.Distance == nil || math.IsNaN(*route.Distance) || math.IsInf(*route.Distance, 0) || *route.Distance < 0.0 ||
		route.Duration == nil || math.IsNaN(*route.Duration) || math.IsInf(*route.Duration, 0) || *route.Duration < 0.0 ||
		(*route.Distance > 0.0 && *route.Duration <= 0.0) {
		return p.unavailable("OSRM returned no usable route summary."), nil
	}

	var geom []Coordinate
	if route.Geometry != nil {
		geom = readProviderGeometry(route.Geometry.Coordinates)
	}
	return &RoadRouteResult{
		Status:        RoadRouteSuccess,
		DistanceKm:    ptr(*route.Distance / 1000.0),
		DurationHours: ptr(*route.Duration / 3600.0),
		Geometry:      geom,
		Source:        "osrm",
		Profile:       p.profile,
		DataVersion:   p.dataVersion,
	}, nil
}

func (p *OSRMRoadRouteProvider) failure(status RoadRouteStatus, message string) *RoadRouteResult {
	return &RoadRouteResult{
		Status:      status,
		Source:      "osrm",
		Profile:     p.profile,
		DataVersion: p.dataVersion,
		Message:     message,
	}
}

func (p *OSRMRoadRouteProvider) unavailable(message string) *RoadRouteResult {
	return p.failure(RoadRouteUnavailable, message)
}

type osrmResponse struct {
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Routes  []osrmRoute `json:"routes"`
}

type osrmRoute struct {
	Distance *float64      `json:"distance"`
	Duration *float64      `json:"duration"`
	Geometry *osrmGeometry `json:"geometry"`
}

type osrmGeometry struct {
	Coordinates [][]float64 `json:"coordinates"`
}

func validateHTTPBaseURL(raw, label string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, argErrorf("The %s base URI cannot be blank.", label)
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() {
		return nil, argErrorf("The %s base URI must be absolute.", label)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, argErrorf("The %s base URI must use HTTP or HTTPS.", label)
	}
	if u.Host == "" {
		return nil, argErrorf("The %s base URI must be absolute.", label)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, argErrorf("The %s base URI cannot contain a query string or fragment.", label)
	}
	return u, nil
}

func normalizeLonForProvider(c Coordinate) Coordinate {
	if c.Longitude >= -180.0 && c.Longitude <= 180.0 {
		return c
	}
	return c.WithNormalizedLongitude()
}

func readProviderGeometry(raw [][]float64) []Coordinate {
	if len(raw) < 2 {
		return nil
	}
	coords := make([]Coordinate, len(raw))
	for i, pos := range raw {
		if len(pos) < 2 {
			return nil
		}
		lon, lat := pos[0], pos[1]
		if math.IsNaN(lon) || math.IsInf(lon, 0) || lon < -180.0 || lon > 180.0 ||
			math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90.0 || lat > 90.0 {
			return nil
		}
		coords[i] = Coordinate{Longitude: lon, Latitude: lat}
	}
	return coords
}

// maxProviderResponseBytes bounds how much of a road provider's reply is held in memory. A
// full-detail route across a continent is a few megabytes.
const maxProviderResponseBytes = 64 << 20

func readProviderBody(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxProviderResponseBytes+1))
	if err == nil && len(body) > maxProviderResponseBytes {
		return nil, fmt.Errorf("the response is larger than %d MiB", maxProviderResponseBytes>>20)
	}
	return body, err
}

// withoutURL drops the request URL that net/http adds to its errors. It holds the endpoints'
// coordinates and possibly a user name, and the message can end up in a leg warning.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
