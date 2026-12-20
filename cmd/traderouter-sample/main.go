package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	traderouter "github.com/skuirrels/TradeRouter.Go/v2"
	"github.com/skuirrels/TradeRouter.Go/v2/caching"
)

func main() {
	printGeoJSON := false
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(arg, "--geojson") {
			printGeoJSON = true
		}
	}

	fmt.Println("TradeRouter.Go sample")
	fmt.Println(strings.Repeat("=", 60))

	// 1. Coordinates in, GeoJSON feature out.
	start := time.Now()
	marseille := traderouter.Coordinate{Longitude: 5.333333, Latitude: 43.333333}
	capeTown := traderouter.Coordinate{Longitude: 18.366667, Latitude: -33.916667}
	opts1 := traderouter.NewOptions()
	opts1.AppendOriginDestination = true
	route := must(traderouter.Calculate(marseille, capeTown, opts1))
	elapsed := time.Since(start)
	printSection("1. Marseille to Cape Town, given as coordinates",
		fmt.Sprintf("%.1f %s, %.1f h at 16 kn, %d points, cold start %d ms",
			route.Properties.Length, route.Properties.Units, route.Properties.DurationHours,
			len(route.Geometry.Positions()), elapsed.Milliseconds()))

	// 2. Passage restrictions: Jebel Ali to St John's, Antigua, avoiding Suez.
	opts2 := traderouter.NewOptions()
	opts2.AddRestrictions(traderouter.PassageSuez)
	opts2.ReturnPassages = true
	viaCape := must(traderouter.Calculate(at("AEJEA"), at("AGSJO"), opts2))
	printSection("2. AEJEA Jebel Ali to AGSJO St John's avoiding Suez",
		fmt.Sprintf("%.0f km via %s", viaCape.Properties.Length, passageNames(viaCape.Properties.TraversedPassages)))

	// 2b. Northwest Passage stays closed unless AllowNorthwest is true.
	opts2bClosed := traderouter.NewOptions()
	opts2bClosed.AddRestrictions(traderouter.PassageSuez)
	opts2bClosed.ReturnPassages = true
	suezClosed := must(traderouter.Calculate(at("NLRTM"), at("JPYOK"), opts2bClosed))

	opts2bArctic := traderouter.NewOptions()
	opts2bArctic.ReturnPassages = true
	opts2bArctic.AllowNorthwest = true
	arctic := must(traderouter.Calculate(at("NLRTM"), at("JPYOK"), opts2bArctic))
	printSection("2b. NLRTM Rotterdam to JPYOK Yokohama, Suez closed, then with AllowNorthwest",
		fmt.Sprintf("%.0f km via %s; %.0f km via %s",
			suezClosed.Properties.Length, passageNames(suezClosed.Properties.TraversedPassages),
			arctic.Properties.Length, passageNames(arctic.Properties.TraversedPassages)))

	// 3. Port codes (UN/LOCODE) directly into CalculateByCode.
	portToPort := must(traderouter.CalculateByCode("FRLEH", "CNTSN", nil))
	printSection("3. FRLEH to CNTSN by port code",
		fmt.Sprintf("%s to %s, %.0f km",
			portToPort.Properties.PortOrigin.Name, portToPort.Properties.PortDest.Name, portToPort.Properties.Length))

	// 4. Inland places resolved to nearest container terminals.
	opts4 := traderouter.NewOptions()
	opts4.IncludePorts = true
	opts4.AppendOriginDestination = true
	opts4.PortParameters = traderouter.NewPortParameters()
	opts4.PortParameters.OnlyTerminals = true
	viaPorts := must(traderouter.Calculate(at("FRPAR"), at("JPTYO"), opts4))
	printSection("4. FRPAR Paris to JPTYO Tokyo via nearest terminals",
		fmt.Sprintf("%s (%s) to %s (%s), %.0f km",
			viaPorts.Properties.PortOrigin.PortCode, viaPorts.Properties.PortOrigin.Name,
			viaPorts.Properties.PortDest.PortCode, viaPorts.Properties.PortDest.Name,
			viaPorts.Properties.Length))

	// 5. Alternative algorithm and units across the antimeridian.
	opts5 := traderouter.NewOptions()
	opts5.Units = traderouter.UnitNauticalMiles
	opts5.Algorithm = "astar"
	transPacific := must(traderouter.Calculate(at("JPYOK"), at("USLAX"), opts5))
	printSection("5. JPYOK Yokohama to USLAX Los Angeles, A*, nautical miles",
		fmt.Sprintf("%.0f %s, %s split at the antimeridian",
			transPacific.Properties.Length, transPacific.Properties.Units, transPacific.Geometry.Type()))

	// 6. Unreachable when every passage is closed.
	opts6 := traderouter.NewOptions()
	opts6.AddRestrictions(traderouter.PassageSuez, traderouter.PassageGibraltar)
	blocked := must(traderouter.Calculate(at("SGSIN"), at("GRPIR"), opts6))
	blockedPts := 0
	if blocked.Geometry != nil {
		blockedPts = len(blocked.Geometry.Positions())
	}
	printSection("6. SGSIN Singapore to GRPIR Piraeus with Suez and Gibraltar closed",
		fmt.Sprintf("%d points, %.0f km", blockedPts, blocked.Properties.Length))

	// 7. Preferred ports per area.
	belgium := []traderouter.Coordinate{
		{Longitude: 2.539, Latitude: 51.129}, {Longitude: 2.658, Latitude: 50.797},
		{Longitude: 3.123, Latitude: 50.780}, {Longitude: 4.180, Latitude: 50.029},
		{Longitude: 4.885, Latitude: 50.153}, {Longitude: 4.844, Latitude: 49.817},
		{Longitude: 5.368, Latitude: 49.660}, {Longitude: 5.463, Latitude: 49.502},
		{Longitude: 5.839, Latitude: 49.606}, {Longitude: 5.738, Latitude: 49.963},
		{Longitude: 6.413, Latitude: 50.380}, {Longitude: 5.740, Latitude: 50.813},
		{Longitude: 5.823, Latitude: 51.124}, {Longitude: 4.706, Latitude: 51.474},
		{Longitude: 3.830, Latitude: 51.621}, {Longitude: 3.315, Latitude: 51.346},
		{Longitude: 2.539, Latitude: 51.129},
	}
	prefAntwerp := must(traderouter.NewPortProps("BEANR", 250, nil))
	prefLeHavre := must(traderouter.NewPortProps("FRLEH", 200, nil))
	areaBelgium := must(traderouter.NewAreaFeature(belgium, "BE", []*traderouter.PortProps{prefAntwerp, prefLeHavre}))
	opts7 := traderouter.NewOptions()
	opts7.IncludePorts = true
	opts7.PortParameters = traderouter.NewPortParameters()
	opts7.PortParameters.PortsInAreasFrom = []*traderouter.AreaFeature{areaBelgium}
	routes := must(traderouter.CalculateRoutes(at("BEBRU"), at("JPTYO"), opts7))
	var routeParts []string
	for _, r := range routes {
		sharePct := 0.0
		if r.Properties.PortOrigin.Share != nil {
			sharePct = *r.Properties.PortOrigin.Share * 100.0
		}
		routeParts = append(routeParts, fmt.Sprintf("%s share %.0f%%: %.0f km",
			r.Properties.PortOrigin.PortCode, sharePct, r.Properties.Length))
	}
	printSection("7. BEBRU Brussels to JPTYO Tokyo with weighted preferred ports", strings.Join(routeParts, "; "))

	// 8. GeoJSON output.
	geoJSON := must(route.ToJSON(printGeoJSON))
	if printGeoJSON {
		printSection("8. GeoJSON", "\n"+geoJSON)
	} else {
		printSection("8. GeoJSON", fmt.Sprintf("%d characters, first 100: %s...", len(geoJSON), geoJSON[:100]))
	}

	// 9. Worked example: Shanghai to London step by step.
	shanghai := must(traderouter.Locate("CNSHG"))
	london := must(traderouter.Locate("GBLON"))
	graph := must(traderouter.DefaultEngine().Graph())
	shgNode := must(graph.FindNearestNode(shanghai.Coordinate))
	lonNode := must(graph.FindNearestNode(london.Coordinate))
	shgLane := must(graph.GetCoordinate(shgNode))
	lonLane := must(graph.GetCoordinate(lonNode))
	opts9Lane := traderouter.NewOptions()
	opts9Lane.ReturnPassages = true
	lanePath := must(traderouter.Calculate(shanghai.Coordinate, london.Coordinate, opts9Lane))
	opts9Fin := traderouter.NewOptions()
	opts9Fin.AppendOriginDestination = true
	finished := must(traderouter.Calculate(shanghai.Coordinate, london.Coordinate, opts9Fin))
	finJSON := must(finished.ToJSON(false))
	printSection("9. CNSHG Shanghai to GBLON London, step by step",
		fmt.Sprintf("request        CNSHG %s (%s) to GBLON %s (%s), km, 16 knots\n"+
			"   snap           Shanghai lane point %.1f km away, London lane point %.1f km away\n"+
			"   shortest path  %d lane points, %.0f km via %s\n"+
			"   finished route %d points, %.0f km, %.1f h\n"+
			"   result         GeoJSON Feature, %d characters",
			shanghai.Name, shanghai.Source, london.Name, london.Source,
			must(traderouter.DistanceKm(shanghai.Coordinate, shgLane)),
			must(traderouter.DistanceKm(london.Coordinate, lonLane)),
			len(lanePath.Geometry.Positions()), lanePath.Properties.Length, passageNames(lanePath.Properties.TraversedPassages),
			len(finished.Geometry.Positions()), finished.Properties.Length, finished.Properties.DurationHours,
			len(finJSON)))

	// 10. Movement with one sea leg.
	plan10 := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.PortWaypoint("GBFXT"), traderouter.ModeRoad).
		ThenTo(traderouter.PortWaypoint("CNSHG"), traderouter.ModeSea).
		DeliverTo(traderouter.PlaceWaypoint("CNSHZ"), traderouter.ModeRoad)
	printMovement("10. Movement with one sea leg", plan10, 20.0, nil)

	// 11. Movement with several sea legs, light 12 t load in one 40-foot container.
	plan11 := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.PortWaypoint("GBFXT"), traderouter.ModeRoad).
		ThenTo(traderouter.PortWaypoint("SGSIN"), traderouter.ModeSea).
		ThenTo(traderouter.PortWaypoint("AUMEL"), traderouter.ModeSea).
		DeliverTo(traderouter.PlaceWaypoint("AUMRS"), traderouter.ModeRoad)
	teu2 := 2.0
	printMovement("11. Movement with several sea legs, a light 12 t load in one 40-foot container", plan11, 12.0, &teu2)

	// 12. Movement with an air leg using built-in road estimates.
	plan12 := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeRoad).
		ThenTo(traderouter.AirportWaypoint("AUMEL"), traderouter.ModeAir).
		DeliverTo(traderouter.PlaceWaypoint("AUMRS"), traderouter.ModeRoad)
	tonnes20 := 20.0
	seaPassages := traderouter.NewOptions()
	seaPassages.ReturnPassages = true
	req12 := traderouter.NewMovementRequest(plan12.Legs()...)
	req12.SeaOptions = seaPassages
	req12.CargoTonnes = &tonnes20
	req12.RoadRoutingMode = traderouter.RoadRoutingEstimateOnly
	printMovementRequest("12. Movement with an air leg using built-in road estimates", req12)

	// 13. Gatwick to Heathrow using built-in road estimate.
	roadPlan := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
		PickupTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeRoad)
	req13 := traderouter.NewMovementRequest(roadPlan.Legs()...)
	req13.CargoTonnes = &tonnes20
	req13.RoadRoutingMode = traderouter.RoadRoutingEstimateOnly
	printMovementRequest("13. Gatwick to Heathrow using the built-in road estimate", req13)

	// 14 & 15. Optional OSRM provider.
	const osrmURLVar = "TRADEROUTER_OSRM_URL"
	osrmURL := strings.TrimSpace(os.Getenv(osrmURLVar))
	osrmClient := &http.Client{Timeout: 5 * time.Second}
	var osrmProvider *traderouter.OSRMRoadRouteProvider
	if osrmURL == "" {
		skipped := fmt.Sprintf("Skipped: set %s=http://127.0.0.1:5000 after starting OSRM as shown in the README.", osrmURLVar)
		printSection("14. Gatwick to Heathrow using an OSRM container", skipped)
		printSection("15. Cape Town to Guildford via Johannesburg and Heathrow using an OSRM container", skipped)
	} else {
		osrmProvider = must(traderouter.NewOSRMRoadRouteProvider(
			osrmClient, osrmURL, "driving", os.Getenv("TRADEROUTER_OSRM_DATA_VERSION"), 10_000.0))
		req14 := traderouter.NewMovementRequest(roadPlan.Legs()...)
		req14.CargoTonnes = &tonnes20
		req14.RoadRouteProvider = osrmProvider
		req14.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		printMovementRequestContext("14. Gatwick to Heathrow using an OSRM container", req14)

		cptPlan := traderouter.PlanFrom(traderouter.PlaceWaypoint("ZACPT")).
			PickupTo(traderouter.AirportWaypoint("ZAJNB"), traderouter.ModeRoad).
			ThenTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeAir).
			DeliverTo(traderouter.PlaceWaypoint("GBGDD"), traderouter.ModeRoad)
		req15 := traderouter.NewMovementRequest(cptPlan.Legs()...)
		req15.CargoTonnes = &tonnes20
		req15.RoadRouteProvider = osrmProvider
		req15.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		printMovementRequestContext("15. Cape Town to Guildford via Johannesburg and Heathrow using an OSRM container", req15)
	}

	// 16 & 17. Optional Google Routes API provider.
	const googleKeyVar = "TRADEROUTER_GOOGLE_MAPS_API_KEY"
	googleKey := strings.TrimSpace(os.Getenv(googleKeyVar))
	if googleKey == "" {
		skipped := fmt.Sprintf("Skipped: set %s to a Google Maps Platform key with the Routes API, as shown in the README.", googleKeyVar)
		printSection("16. Gatwick to Heathrow using the Google Routes API", skipped)
		printSection("17. Cape Town to Guildford via Johannesburg and Heathrow using the Google Routes API", skipped)
	} else {
		googleClient := &http.Client{Timeout: 10 * time.Second}
		googleProvider := must(traderouter.NewGoogleRoutesRoadRouteProvider(googleClient, googleKey, "DRIVE", 10_000.0, ""))
		req16 := traderouter.NewMovementRequest(roadPlan.Legs()...)
		req16.CargoTonnes = &tonnes20
		req16.RoadRouteProvider = googleProvider
		req16.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		printMovementRequestContext("16. Gatwick to Heathrow using the Google Routes API", req16)

		cptPlan := traderouter.PlanFrom(traderouter.PlaceWaypoint("ZACPT")).
			PickupTo(traderouter.AirportWaypoint("ZAJNB"), traderouter.ModeRoad).
			ThenTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeAir).
			DeliverTo(traderouter.PlaceWaypoint("GBGDD"), traderouter.ModeRoad)
		req17 := traderouter.NewMovementRequest(cptPlan.Legs()...)
		req17.CargoTonnes = &tonnes20
		req17.RoadRouteProvider = googleProvider
		req17.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		printMovementRequestContext("17. Cape Town to Guildford via Johannesburg and Heathrow using the Google Routes API", req17)
	}

	// 18. Optional cached OSRM example.
	const cachedTitle = "18. Two movements sharing the Gatwick to Heathrow leg through a road-route cache"
	cachePartition := strings.TrimSpace(os.Getenv("TRADEROUTER_ROAD_CACHE_PARTITION"))
	cacheDaysStr := strings.TrimSpace(os.Getenv("TRADEROUTER_ROAD_CACHE_DAYS"))
	if osrmProvider == nil {
		printSection(cachedTitle, fmt.Sprintf("Skipped: set %s as for examples 14 and 15.", osrmURLVar))
	} else if cachePartition == "" || cacheDaysStr == "" {
		printSection(cachedTitle, "Skipped: set TRADEROUTER_ROAD_CACHE_PARTITION and TRADEROUTER_ROAD_CACHE_DAYS, as shown in the README.")
	} else {
		days, err := strconv.Atoi(cacheDaysStr)
		if err != nil || days < 1 {
			fmt.Fprintf(os.Stderr, "TRADEROUTER_ROAD_CACHE_DAYS must be a whole number of days of at least 1. Received: %s\n", cacheDaysStr)
			os.Exit(1)
		}
		counted := &countingProvider{inner: osrmProvider}
		store := must(caching.NewDistributedRoadRouteCache(caching.NewMemoryByteCache(), caching.DefaultKeyPrefix))
		cacheOpts := caching.NewRoadRouteCacheOptions(cachePartition, time.Duration(days)*24*time.Hour)
		cached := must(caching.NewCachingRoadRouteProvider(counted, store, cacheOpts))

		req18a := traderouter.NewMovementRequest(roadPlan.Legs()...)
		req18a.CargoTonnes = &tonnes20
		req18a.RoadRouteProvider = cached
		req18a.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		heathrowOnly := must(traderouter.CalculateMovementContext(context.Background(), req18a))

		plan18b := traderouter.PlanFrom(traderouter.PlaceWaypoint("GBLGW")).
			PickupTo(traderouter.AirportWaypoint("GBLHR"), traderouter.ModeRoad).
			ThenTo(traderouter.AirportWaypoint("ZAJNB"), traderouter.ModeAir).
			DeliverTo(traderouter.PlaceWaypoint("ZACPT"), traderouter.ModeRoad)
		req18b := traderouter.NewMovementRequest(plan18b.Legs()...)
		req18b.CargoTonnes = &tonnes20
		req18b.RoadRouteProvider = cached
		req18b.RoadRoutingMode = traderouter.RoadRoutingRequireNetwork
		onToCapeTown := must(traderouter.CalculateMovementContext(context.Background(), req18b))

		roadLegs := 0
		for _, leg := range append(append([]*traderouter.LegResult{}, heathrowOnly.Legs...), onToCapeTown.Legs...) {
			if leg.Leg.Mode == traderouter.ModeRoad {
				roadLegs++
			}
		}
		fmt.Println()
		fmt.Println(cachedTitle)
		fmt.Println(onToCapeTown.ToText(true))
		fmt.Printf("   %d road legs across the two movements took %d OSRM calls; Gatwick to Heathrow was %.1f km both times, the second from cache partition %s.\n",
			roadLegs, counted.calls.Load(), heathrowOnly.Legs[0].Length(), cachePartition)
	}
}

func printMovement(title string, plan *traderouter.MovementPlan, tonnes float64, teu *float64) {
	if plan.Err() != nil {
		panic(plan.Err())
	}
	opts := traderouter.NewOptions()
	opts.ReturnPassages = true
	req := traderouter.NewMovementRequest(plan.Legs()...)
	req.SeaOptions = opts
	req.CargoTonnes = &tonnes
	req.CargoTeu = teu
	printMovementRequest(title, req)
}

func printMovementRequest(title string, req *traderouter.MovementRequest) {
	res := must(traderouter.CalculateMovement(req))
	fmt.Println()
	fmt.Println(title)
	fmt.Println(res.ToText(true))
}

func printMovementRequestContext(title string, req *traderouter.MovementRequest) {
	res := must(traderouter.CalculateMovementContext(context.Background(), req))
	fmt.Println()
	fmt.Println(title)
	fmt.Println(res.ToText(true))
}

func passageNames(tags *[]string) string {
	if tags == nil || len(*tags) == 0 {
		return ""
	}
	names := make([]string, 0, len(*tags))
	for _, t := range *tags {
		names = append(names, must(traderouter.PassageDisplayName(t)))
	}
	return strings.Join(names, ", ")
}

func at(code string) traderouter.Coordinate {
	return must(traderouter.Locate(code)).Coordinate
}

func printSection(title, detail string) {
	fmt.Println()
	fmt.Println(title)
	fmt.Println("   " + detail)
}

type countingProvider struct {
	inner traderouter.RoadRouteProvider
	calls atomic.Int64
}

func (c *countingProvider) Route(ctx context.Context, req traderouter.RoadRouteRequest) (*traderouter.RoadRouteResult, error) {
	c.calls.Add(1)
	return c.inner.Route(ctx, req)
}

func must[T any](v T, err error) T {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	return v
}
