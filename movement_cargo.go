package traderouter

const cargoToleranceKg = 0.5

type legCargo struct {
	kg           *float64
	teu          *float64
	fromMovement bool
	evenSplit    bool
}

type sideCargoTotals struct {
	kg        *float64
	teu       *float64
	evenSplit bool
	estimated bool
}

func resolveMovementCargo(req *MovementRequest, topology *movementTopology) ([]legCargo, error) {
	legs := req.Legs
	cargo := make([]legCargo, len(legs))

	var movementKg *float64
	if req.CargoTonnes != nil {
		kg := *req.CargoTonnes * 1000.0
		movementKg = &kg
	}
	defaultCargo := legCargo{
		kg:           copyFloatPtr(movementKg),
		teu:          copyFloatPtr(req.CargoTeu),
		fromMovement: true,
	}
	for i := range cargo {
		cargo[i] = defaultCargo
	}

	var estimatedKg *float64
	if movementKg != nil {
		estimatedKg = copyFloatPtr(movementKg)
	} else if req.CargoTeu != nil {
		v := *req.CargoTeu * req.Emissions.AverageTonnesPerTeu * 1000.0
		estimatedKg = &v
	}

	pickup, err := resolveSideCargo(legs, topology.pickupRuns, LegPickup, movementKg, estimatedKg, movementKg == nil, cargo)
	if err != nil {
		return nil, err
	}

	var collected *legCargo
	if req.CargoTonnes == nil && req.CargoTeu == nil && pickup != nil && (pickup.kg != nil || pickup.teu != nil) {
		c := legCargo{
			kg:           copyFloatPtr(pickup.kg),
			teu:          copyFloatPtr(pickup.teu),
			fromMovement: false,
			evenSplit:    pickup.evenSplit,
		}
		collected = &c
		for _, idx := range topology.mainLegs {
			cargo[idx] = c
		}
	}

	var mainKg *float64
	if movementKg != nil {
		mainKg = movementKg
	} else if pickup != nil && !pickup.estimated {
		mainKg = pickup.kg
	}
	var deliveryPool *float64
	if mainKg != nil {
		deliveryPool = mainKg
	} else if pickup != nil && pickup.kg != nil {
		deliveryPool = pickup.kg
	} else {
		deliveryPool = estimatedKg
	}

	delivery, err := resolveSideCargo(legs, topology.deliveryRuns, LegDelivery, mainKg, deliveryPool, mainKg == nil, cargo)
	if err != nil {
		return nil, err
	}

	if len(topology.mainLegs) > 0 && collected == nil && req.CargoTonnes == nil && req.CargoTeu == nil &&
		delivery != nil && (delivery.kg != nil || delivery.teu != nil) {
		main := legCargo{
			kg:           copyFloatPtr(delivery.kg),
			teu:          copyFloatPtr(delivery.teu),
			fromMovement: false,
			evenSplit:    delivery.evenSplit,
		}
		for _, idx := range topology.mainLegs {
			cargo[idx] = main
		}
	}
	return cargo, nil
}

func resolveSideCargo(
	legs []*MovementLeg,
	runs []*topologyRun,
	side LegKind,
	limitKg *float64,
	poolKg *float64,
	poolIsEstimate bool,
	cargo []legCargo,
) (*sideCargoTotals, error) {
	var stops []int
	for _, r := range runs {
		stops = append(stops, r.legs...)
	}
	if len(stops) == 0 {
		return nil, nil
	}

	anyKg := false
	anyTeu := false
	var statedKg float64
	missing := 0
	for _, idx := range stops {
		if legs[idx].StopKg != nil {
			anyKg = true
			statedKg += *legs[idx].StopKg
		} else {
			missing++
		}
		if legs[idx].StopTeu != nil {
			anyTeu = true
		}
	}

	if !anyKg && !anyTeu && len(stops) == 1 {
		return nil, nil
	}

	sideName, _ := side.WireString()
	if limitKg != nil && statedKg > *limitKg+cargoToleranceKg {
		return nil, argErrorf("The %s stops add up to %s kg, more than the %s kg the movement carries.",
			sideName, formatNumberCommas(statedKg, 0), formatNumberCommas(*limitKg, 0))
	}

	var shareKg *float64
	if missing > 0 {
		if anyKg && limitKg == nil {
			verb := "stops have"
			if missing == 1 {
				verb = "stop has"
			}
			return nil, argErrorf("%d %s %s no weight, and the movement has no total weight to share among them. Give every stop a weight, or set the movement's cargo weight.",
				missing, sideName, verb)
		}
		pool := poolKg
		if anyKg {
			pool = limitKg
		}
		if pool != nil {
			if anyKg && *pool-statedKg <= cargoToleranceKg {
				plural := "s"
				if missing == 1 {
					plural = ""
				}
				return nil, argErrorf("The %s stops with a weight add up to %s kg, leaving nothing of the %s kg the movement carries for %d stop%s without one.",
					sideName, formatNumberCommas(statedKg, 0), formatNumberCommas(*pool, 0), missing, plural)
			}
			s := (*pool - statedKg) / float64(missing)
			shareKg = &s
		}
	}

	splitShares := shareKg != nil && len(stops) > 1
	sideKgVal := 0.0
	sideKgValid := true
	var sideTeuVal float64
	sideSplit := false

	for _, run := range runs {
		order := run.legs
		if side == LegDelivery {
			rev := make([]int, len(run.legs))
			for i, v := range run.legs {
				rev[len(run.legs)-1-i] = v
			}
			order = rev
		}

		kgVal := 0.0
		kgValid := true
		var teuPtr *float64
		split := false
		for _, idx := range order {
			leg := legs[idx]
			stopKg := leg.StopKg
			if stopKg == nil {
				stopKg = shareKg
			}
			if !kgValid || stopKg == nil {
				kgValid = false
			} else {
				kgVal += *stopKg
			}
			if leg.StopTeu != nil {
				v := *leg.StopTeu
				if teuPtr != nil {
					v += *teuPtr
				}
				teuPtr = &v
			}
			if leg.StopKg == nil && splitShares {
				split = true
			}
			var legKgPtr *float64
			if kgValid {
				k := kgVal
				legKgPtr = &k
			}
			cargo[idx] = legCargo{
				kg:           legKgPtr,
				teu:          copyFloatPtr(teuPtr),
				fromMovement: false,
				evenSplit:    split,
			}
		}

		if !sideKgValid || !kgValid {
			sideKgValid = false
		} else {
			sideKgVal += kgVal
		}
		if teuPtr != nil {
			sideTeuVal += *teuPtr
		}
		if split {
			sideSplit = true
		}
	}

	var outKg *float64
	if sideKgValid {
		outKg = &sideKgVal
	}
	var outTeu *float64
	if anyTeu {
		outTeu = &sideTeuVal
	}
	estimated := shareKg != nil && !anyKg && poolIsEstimate
	return &sideCargoTotals{
		kg:        outKg,
		teu:       outTeu,
		evenSplit: sideSplit,
		estimated: estimated,
	}, nil
}
