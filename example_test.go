package traderouter_test

import (
	"fmt"
	"log"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
)

// Keeps the README's multi-leg movement example compiling and running.
func ExampleCalculateMovementPlan() {
	plan := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.PortWaypoint("GBFXT"), traderouter.ModeRoad).
		ThenTo(traderouter.PortWaypoint("SGSIN"), traderouter.ModeSea).
		ThenTo(traderouter.PortWaypoint("AUMEL"), traderouter.ModeSea).
		DeliverTo(traderouter.PlaceWaypoint("AUMRS"), traderouter.ModeRoad)

	tonnes := 12.0
	teu := 2.0
	opts := traderouter.NewOptions()
	opts.ReturnPassages = true

	result, err := traderouter.CalculateMovementPlan(plan, nil, opts, nil, &tonnes, &teu)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(result.Legs), "legs;", result.ToText(true) != "")
	// Output: 4 legs; true
}
