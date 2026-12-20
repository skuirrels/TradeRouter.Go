package traderouter

import (
	"math"
	"strings"
)

type topologyRun struct {
	kind LegKind
	name *string
	legs []int
}

type movementTopology struct {
	pickupRuns   []*topologyRun
	mainLegs     []int
	deliveryRuns []*topologyRun
	predecessors [][]int
	runOf        []*topologyRun
}

func buildMovementTopology(legs []*MovementLeg) (*movementTopology, error) {
	var pickupRuns []*topologyRun
	var mainLegs []int
	var deliveryRuns []*topologyRun
	phase := 0 // 0 pickups, 1 main, 2 deliveries

	for i, leg := range legs {
		seq := i + 1
		if leg.Run != nil && strings.TrimSpace(*leg.Run) == "" {
			return nil, argErrorf("Movement leg %d has a blank run name.", seq)
		}
		if err := validateStopCargo(leg.StopKg, seq, "weight"); err != nil {
			return nil, err
		}
		if err := validateStopCargo(leg.StopTeu, seq, "TEU count"); err != nil {
			return nil, err
		}

		switch leg.Kind {
		case LegPickup:
			if phase > 0 {
				return nil, argErrorf("Pickup leg %d must come before every main-carriage and delivery leg.", seq)
			}
			var err error
			pickupRuns, err = addLegToRun(pickupRuns, LegPickup, leg.Run, i)
			if err != nil {
				return nil, err
			}
		case LegMain:
			if phase > 1 {
				return nil, argErrorf("Delivery leg %d must come after every pickup and main-carriage leg.", seq-1)
			}
			if leg.Run != nil {
				return nil, argErrorf("Main-carriage leg %d cannot belong to a run; only pickup and delivery legs can.", seq)
			}
			if leg.StopKg != nil || leg.StopTeu != nil {
				return nil, argErrorf("Main-carriage leg %d cannot carry stop cargo; it takes its cargo from the movement.", seq)
			}
			phase = 1
			mainLegs = append(mainLegs, i)
		default:
			phase = 2
			var err error
			deliveryRuns, err = addLegToRun(deliveryRuns, LegDelivery, leg.Run, i)
			if err != nil {
				return nil, err
			}
		}
	}

	n := len(legs)
	preds := make([][]int, n)
	runOf := make([]*topologyRun, n)

	pickupEnds := make([]int, len(pickupRuns))
	for rIdx, run := range pickupRuns {
		pickupEnds[rIdx] = run.legs[len(run.legs)-1]
		for j, legIdx := range run.legs {
			runOf[legIdx] = run
			if j > 0 {
				preds[legIdx] = []int{run.legs[j-1]}
			}
		}
	}

	for j, legIdx := range mainLegs {
		if j == 0 {
			preds[legIdx] = pickupEnds
		} else {
			preds[legIdx] = []int{mainLegs[j-1]}
		}
	}

	deliveryStart := pickupEnds
	if len(mainLegs) > 0 {
		deliveryStart = []int{mainLegs[len(mainLegs)-1]}
	}
	for _, run := range deliveryRuns {
		for j, legIdx := range run.legs {
			runOf[legIdx] = run
			if j == 0 {
				preds[legIdx] = deliveryStart
			} else {
				preds[legIdx] = []int{run.legs[j-1]}
			}
		}
	}

	return &movementTopology{
		pickupRuns:   pickupRuns,
		mainLegs:     mainLegs,
		deliveryRuns: deliveryRuns,
		predecessors: preds,
		runOf:        runOf,
	}, nil
}

func sameRunName(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func addLegToRun(runs []*topologyRun, kind LegKind, name *string, index int) ([]*topologyRun, error) {
	if len(runs) > 0 && sameRunName(runs[len(runs)-1].name, name) {
		runs[len(runs)-1].legs = append(runs[len(runs)-1].legs, index)
		return runs, nil
	}
	for _, r := range runs {
		if sameRunName(r.name, name) {
			label := "unnamed"
			if name != nil {
				label = `"` + *name + `"`
			}
			wire, _ := kind.WireString()
			return nil, argErrorf("The legs of %s run %s must be consecutive; leg %d is separated from the rest of its run.", wire, label, index+1)
		}
	}
	return append(runs, &topologyRun{kind: kind, name: name, legs: []int{index}}), nil
}

func validateStopCargo(val *float64, seq int, what string) error {
	if val != nil && (math.IsNaN(*val) || math.IsInf(*val, 0) || *val <= 0) {
		return rangeErrorf("request", "Stop %s on movement leg %d must be finite and positive.", what, seq)
	}
	return nil
}
