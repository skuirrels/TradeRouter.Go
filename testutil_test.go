package traderouter

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

func almostEqual(t *testing.T, got, want, tol float64, msg string) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > tol {
		t.Fatalf("%s: got %.9f, want %.9f (tol %.9g, diff %.9g)", msg, got, want, tol, math.Abs(got-want))
	}
}

func newTestPort(code, name, country string, lon, lat, terminal float64, toCountries ...string) *Port {
	if toCountries == nil {
		toCountries = []string{}
	}
	return &Port{
		PortCode:     code,
		Name:         name,
		Country:      country,
		TerminalFlag: terminal,
		ToCountries:  toCountries,
		Coordinate:   Coordinate{Longitude: lon, Latitude: lat},
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func mockHTTPResponseWithHeaders(status int, body string, headers map[string]string) *http.Response {
	h := http.Header{"Content-Type": []string{"application/json"}}
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

type funcRoadProvider struct {
	fn func(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error)
}

func (p *funcRoadProvider) Route(ctx context.Context, req RoadRouteRequest) (*RoadRouteResult, error) {
	return p.fn(ctx, req)
}

func f64Ptr(v float64) *float64 { return &v }
func strPtr(s string) *string   { return &s }

func assertErrIs(t *testing.T, err, target error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error matching %v (substr %q), got nil", target, substr)
	}
	if target != nil && !errors.Is(err, target) {
		t.Fatalf("expected errors.Is(%v), got %v", target, err)
	}
	if substr != "" && !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(substr)) {
		t.Fatalf("expected error containing %q, got %q", substr, err.Error())
	}
}
