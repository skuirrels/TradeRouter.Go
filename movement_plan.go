package traderouter

import (
	"math"
	"strconv"
	"strings"
)

// Waypoint is a typed endpoint in a fluent MovementPlan.
type Waypoint struct {
	loc  Location
	kind WaypointKind
	err  error
}

// Kind returns the endpoint's declared transport role.
func (w Waypoint) Kind() WaypointKind { return w.kind }

// Code returns the endpoint's UN/LOCODE, or empty string for coordinate-only waypoints.
func (w Waypoint) Code() string { return w.loc.Code }

// Err returns any validation error encountered while constructing the waypoint.
func (w Waypoint) Err() error { return w.err }

func waypointFromCode(code string, kind WaypointKind) Waypoint {
	loc, err := LocationFromCode(code)
	return Waypoint{loc: loc, kind: kind, err: err}
}

// PlaceWaypoint creates a general place waypoint identified by UN/LOCODE.
func PlaceWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointPlace) }

// PortWaypoint creates a maritime port waypoint identified by UN/LOCODE.
func PortWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointPort) }

// AirportWaypoint creates an airport waypoint identified by UN/LOCODE.
func AirportWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointAirport) }

// StationWaypoint creates a rail station waypoint identified by UN/LOCODE.
func StationWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointStation) }

// TerminalWaypoint creates a terminal waypoint identified by UN/LOCODE.
func TerminalWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointTerminal) }

// DepotWaypoint creates a depot waypoint identified by UN/LOCODE.
func DepotWaypoint(code string) Waypoint { return waypointFromCode(code, WaypointDepot) }

// WaypointAt creates an unclassified waypoint at an exact coordinate.
func WaypointAt(coord Coordinate, name string) Waypoint {
	return Waypoint{loc: LocationFromCoordinate(coord, name), kind: WaypointUnspecified}
}

// WaypointFrom creates a typed waypoint from a caller-supplied Location.
func WaypointFrom(loc Location, kind WaypointKind) Waypoint {
	if !kind.IsValid() {
		return Waypoint{err: rangeErrorf("kind", "Unknown waypoint kind: %d", kind)}
	}
	return Waypoint{loc: loc.clone(), kind: kind}
}

type runStop struct {
	waypoint Waypoint
	mode     TransportMode
	kg       *float64
	teu      *float64
}

type runHub struct {
	waypoint Waypoint
	mode     TransportMode
}

// PickupRun represents one pickup vehicle collecting at one or more stops before arriving at the hub.
type PickupRun struct {
	stops []runStop
	hub   *runHub
	err   error
}

// CollectFrom starts a pickup run with its first collection.
func CollectFrom(origin Waypoint, kg, teu *float64) *PickupRun {
	if origin.err != nil {
		return &PickupRun{err: origin.err}
	}
	if err := validateRunCargo(kg, teu); err != nil {
		return &PickupRun{err: err}
	}
	return &PickupRun{
		stops: []runStop{{waypoint: origin, mode: ModeRoad, kg: copyFloatPtr(kg), teu: copyFloatPtr(teu)}},
	}
}

// ThenCollectFrom adds another collection stop reached from the previous stop by mode.
func (r *PickupRun) ThenCollectFrom(stop Waypoint, by TransportMode, kg, teu *float64) *PickupRun {
	if r == nil {
		return &PickupRun{err: argErrorf("pickup run cannot be nil")}
	}
	if r.err != nil {
		return &PickupRun{err: r.err}
	}
	if stop.err != nil {
		return &PickupRun{err: stop.err}
	}
	if err := validateRunMode(by); err != nil {
		return &PickupRun{err: err}
	}
	if err := validateRunCargo(kg, teu); err != nil {
		return &PickupRun{err: err}
	}
	if r.hub != nil {
		return &PickupRun{err: opErrorf("No collection can be added after the run has gone to the hub.")}
	}
	next := make([]runStop, len(r.stops)+1)
	copy(next, r.stops)
	next[len(r.stops)] = runStop{waypoint: stop, mode: by, kg: copyFloatPtr(kg), teu: copyFloatPtr(teu)}
	return &PickupRun{stops: next}
}

// To ends the pickup run at the hub where main carriage begins.
func (r *PickupRun) To(hub Waypoint, by TransportMode) *PickupRun {
	if r == nil {
		return &PickupRun{err: argErrorf("pickup run cannot be nil")}
	}
	if r.err != nil {
		return &PickupRun{err: r.err}
	}
	if hub.err != nil {
		return &PickupRun{err: hub.err}
	}
	if err := validateRunMode(by); err != nil {
		return &PickupRun{err: err}
	}
	if r.hub != nil {
		return &PickupRun{err: opErrorf("The run already ends at a hub.")}
	}
	copied := make([]runStop, len(r.stops))
	copy(copied, r.stops)
	return &PickupRun{stops: copied, hub: &runHub{waypoint: hub, mode: by}}
}

// Err returns any validation error encountered while constructing the pickup run.
func (r *PickupRun) Err() error {
	if r == nil {
		return nil
	}
	return r.err
}

// DeliveryRun represents one delivery vehicle leaving the hub and dropping at one or more stops.
type DeliveryRun struct {
	stops []runStop
	err   error
}

// DropAt starts a delivery run with its first drop.
func DropAt(stop Waypoint, by TransportMode, kg, teu *float64) *DeliveryRun {
	s, err := makeRunStop(stop, by, kg, teu)
	if err != nil {
		return &DeliveryRun{err: err}
	}
	return &DeliveryRun{stops: []runStop{s}}
}

// ThenDropAt adds another drop to the delivery run.
func (r *DeliveryRun) ThenDropAt(stop Waypoint, by TransportMode, kg, teu *float64) *DeliveryRun {
	if r == nil {
		return &DeliveryRun{err: argErrorf("delivery run cannot be nil")}
	}
	if r.err != nil {
		return &DeliveryRun{err: r.err}
	}
	s, err := makeRunStop(stop, by, kg, teu)
	if err != nil {
		return &DeliveryRun{err: err}
	}
	next := make([]runStop, len(r.stops)+1)
	copy(next, r.stops)
	next[len(r.stops)] = s
	return &DeliveryRun{stops: next}
}

// Err returns any validation error encountered while constructing the delivery run.
func (r *DeliveryRun) Err() error {
	if r == nil {
		return nil
	}
	return r.err
}

// MovementPlan is an immutable fluent builder for multi-leg movements.
// Any validation error is deferred to Err() and surfaced when the plan is calculated.
type MovementPlan struct {
	legs       []*MovementLeg
	current    Waypoint
	isComplete bool
	err        error
}

// PlanFrom starts a movement plan at origin.
func PlanFrom(origin Waypoint) *MovementPlan {
	if origin.err != nil {
		return &MovementPlan{err: origin.err}
	}
	return &MovementPlan{current: origin}
}

// PlanFromPickups starts a movement plan with one or more pickup runs ending at the same hub.
func PlanFromPickups(runs ...*PickupRun) *MovementPlan {
	if len(runs) == 0 {
		return &MovementPlan{err: argErrorf("At least one pickup run is needed.")}
	}
	var legs []*MovementLeg
	var hub *Waypoint
	for rIdx, run := range runs {
		if run == nil {
			return &MovementPlan{err: argErrorf("Pickup run %d is null.", rIdx+1)}
		}
		if run.err != nil {
			return &MovementPlan{err: run.err}
		}
		if run.hub == nil {
			return &MovementPlan{err: argErrorf("Pickup run %d has no hub. End it with To(hub, mode).", rIdx+1)}
		}
		if hub != nil && !sameWaypointPlace(*hub, run.hub.waypoint) {
			return &MovementPlan{err: argErrorf(
				"Pickup run %d ends at %s, but pickup run 1 ends at %s. Every pickup run must end at the same hub.",
				rIdx+1, run.hub.waypoint.loc.String(), hub.loc.String())}
		}
		if hub == nil {
			h := run.hub.waypoint
			hub = &h
		}
		name := strconv.Itoa(rIdx + 1)
		for i, stop := range run.stops {
			var to Waypoint
			var mode TransportMode
			if i+1 < len(run.stops) {
				to = run.stops[i+1].waypoint
				mode = run.stops[i+1].mode
			} else {
				to = run.hub.waypoint
				mode = run.hub.mode
			}
			n := name
			legs = append(legs, &MovementLeg{
				From:     stop.waypoint.loc,
				To:       to.loc,
				Mode:     mode,
				Kind:     LegPickup,
				FromKind: stop.waypoint.kind,
				ToKind:   to.kind,
				Run:      &n,
				StopKg:   copyFloatPtr(stop.kg),
				StopTeu:  copyFloatPtr(stop.teu),
			})
		}
	}
	return &MovementPlan{legs: legs, current: *hub}
}

// Legs returns independent copies of the legs accumulated so far.
func (p *MovementPlan) Legs() []*MovementLeg {
	if p == nil {
		return nil
	}
	out := make([]*MovementLeg, len(p.legs))
	for i, leg := range p.legs {
		out[i] = leg.clone()
	}
	return out
}

// Err returns any validation error encountered while constructing the plan.
func (p *MovementPlan) Err() error {
	if p == nil {
		return nil
	}
	return p.err
}

// PickupTo adds a first-mile pickup leg.
func (p *MovementPlan) PickupTo(dest Waypoint, by TransportMode) *MovementPlan {
	if p == nil {
		return &MovementPlan{err: argErrorf("movement plan cannot be nil")}
	}
	if p.err != nil {
		return &MovementPlan{err: p.err}
	}
	for _, leg := range p.legs {
		if leg.Kind != LegPickup || leg.Run != nil {
			return &MovementPlan{err: opErrorf(
				"Pickup legs must be the first legs in a movement plan, and PickupTo cannot follow PlanFromPickups.")}
		}
	}
	return p.appendLeg(dest, by, LegPickup, false)
}

// ThenTo adds a main-carriage leg.
func (p *MovementPlan) ThenTo(dest Waypoint, by TransportMode) *MovementPlan {
	if p == nil {
		return &MovementPlan{err: argErrorf("movement plan cannot be nil")}
	}
	if p.err != nil {
		return &MovementPlan{err: p.err}
	}
	for _, leg := range p.legs {
		if leg.Kind == LegDelivery {
			return &MovementPlan{err: opErrorf("No leg can be added after the delivery leg.")}
		}
	}
	return p.appendLeg(dest, by, LegMain, false)
}

// DeliverTo adds a final delivery leg.
func (p *MovementPlan) DeliverTo(dest Waypoint, by TransportMode) *MovementPlan {
	if p == nil {
		return &MovementPlan{err: argErrorf("movement plan cannot be nil")}
	}
	if p.err != nil {
		return &MovementPlan{err: p.err}
	}
	return p.appendLeg(dest, by, LegDelivery, false)
}

// DeliverToEach adds one or more delivery runs starting at the current waypoint and marks the plan complete.
func (p *MovementPlan) DeliverToEach(runs ...*DeliveryRun) *MovementPlan {
	if p == nil {
		return &MovementPlan{err: argErrorf("movement plan cannot be nil")}
	}
	if p.err != nil {
		return &MovementPlan{err: p.err}
	}
	if len(runs) == 0 {
		return &MovementPlan{err: argErrorf("At least one delivery run is needed.")}
	}
	if p.isComplete {
		return &MovementPlan{err: opErrorf("No leg can be added after the delivery leg.")}
	}
	for _, leg := range p.legs {
		if leg.Kind == LegDelivery {
			return &MovementPlan{err: opErrorf("No leg can be added after the delivery leg.")}
		}
	}

	legs := make([]*MovementLeg, len(p.legs))
	copy(legs, p.legs)
	last := p.current
	for rIdx, run := range runs {
		if run == nil {
			return &MovementPlan{err: argErrorf("Delivery run %d is null.", rIdx+1)}
		}
		if run.err != nil {
			return &MovementPlan{err: run.err}
		}
		name := strconv.Itoa(rIdx + 1)
		from := p.current
		for _, stop := range run.stops {
			n := name
			legs = append(legs, &MovementLeg{
				From:     from.loc,
				To:       stop.waypoint.loc,
				Mode:     stop.mode,
				Kind:     LegDelivery,
				FromKind: from.kind,
				ToKind:   stop.waypoint.kind,
				Run:      &n,
				StopKg:   copyFloatPtr(stop.kg),
				StopTeu:  copyFloatPtr(stop.teu),
			})
			from = stop.waypoint
		}
		last = from
	}
	return &MovementPlan{legs: legs, current: last, isComplete: true}
}

func (p *MovementPlan) appendLeg(dest Waypoint, mode TransportMode, kind LegKind, completes bool) *MovementPlan {
	if dest.err != nil {
		return &MovementPlan{err: dest.err}
	}
	if p.isComplete {
		return &MovementPlan{err: opErrorf("No leg can be added after the delivery leg.")}
	}
	if !mode.IsValid() {
		return &MovementPlan{err: rangeErrorf("mode", "Unknown transport mode: %d", mode)}
	}
	legs := make([]*MovementLeg, len(p.legs)+1)
	copy(legs, p.legs)
	legs[len(p.legs)] = &MovementLeg{
		From:     p.current.loc,
		To:       dest.loc,
		Mode:     mode,
		Kind:     kind,
		FromKind: p.current.kind,
		ToKind:   dest.kind,
	}
	return &MovementPlan{legs: legs, current: dest, isComplete: completes}
}

func sameWaypointPlace(a, b Waypoint) bool {
	if a.Code() != "" && b.Code() != "" {
		return strings.EqualFold(a.Code(), b.Code())
	}
	if a.loc.Coordinate != nil && b.loc.Coordinate != nil {
		return *a.loc.Coordinate == *b.loc.Coordinate
	}
	return true
}

func makeRunStop(stop Waypoint, by TransportMode, kg, teu *float64) (runStop, error) {
	if stop.err != nil {
		return runStop{}, stop.err
	}
	if err := validateRunMode(by); err != nil {
		return runStop{}, err
	}
	if err := validateRunCargo(kg, teu); err != nil {
		return runStop{}, err
	}
	return runStop{waypoint: stop, mode: by, kg: copyFloatPtr(kg), teu: copyFloatPtr(teu)}, nil
}

func validateRunMode(mode TransportMode) error {
	if !mode.IsValid() {
		return rangeErrorf("mode", "Unknown transport mode: %d", mode)
	}
	return nil
}

func validateRunCargo(kg, teu *float64) error {
	if kg != nil && (math.IsNaN(*kg) || math.IsInf(*kg, 0) || *kg <= 0) {
		return rangeErrorf("kg", "Stop weight must be finite and positive.")
	}
	if teu != nil && (math.IsNaN(*teu) || math.IsInf(*teu, 0) || *teu <= 0) {
		return rangeErrorf("teu", "Stop TEU count must be finite and positive.")
	}
	return nil
}

func copyFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Kg returns a pointer to v for optional stop weight arguments.
func Kg(v float64) *float64 { return &v }

// Teu returns a pointer to v for optional stop TEU arguments.
func Teu(v float64) *float64 { return &v }
