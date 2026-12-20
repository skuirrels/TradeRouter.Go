package traderouter

import (
	"context"
	"sync"
)

var (
	activeEngineMu sync.RWMutex
	activeEngine   Engine
)

// EngineInstance returns the active global Engine (defaults to DefaultEngine()).
func EngineInstance() Engine {
	activeEngineMu.RLock()
	e := activeEngine
	activeEngineMu.RUnlock()
	if e != nil {
		return e
	}
	return DefaultEngine()
}

// SetEngine replaces the active global Engine. Passing nil resets to DefaultEngine().
func SetEngine(engine Engine) {
	activeEngineMu.Lock()
	activeEngine = engine
	activeEngineMu.Unlock()
}

// ResetEngine resets the active global Engine back to DefaultEngine().
func ResetEngine() {
	SetEngine(nil)
}

// Calculate calculates the shortest sea route between origin and destination using opts (or defaults if nil).
func Calculate(origin, destination Coordinate, opts *Options) (*Feature, error) {
	return EngineInstance().CalculateRoute(origin, destination, opts)
}

// CalculateLonLat calculates the shortest sea route between individual lon/lat coordinates.
func CalculateLonLat(originLon, originLat, destLon, destLat float64, opts *Options) (*Feature, error) {
	return EngineInstance().CalculateRouteLonLat(originLon, originLat, destLon, destLat, opts)
}

// CalculateByCode calculates the shortest sea route between two port UN/LOCODEs or aliases.
func CalculateByCode(originPortCode, destPortCode string, opts *Options) (*Feature, error) {
	return EngineInstance().CalculateRouteByCode(originPortCode, destPortCode, opts)
}

// CalculateRoutes calculates maritime route(s), returning multiple features when area matrices match multiple ports.
func CalculateRoutes(origin, destination Coordinate, opts *Options) ([]*Feature, error) {
	return EngineInstance().CalculateRoutes(origin, destination, opts)
}

// Locate resolves a UN/LOCODE to a position using the embedded port list and UN/LOCODE list.
func Locate(code string) (ResolvedLocation, error) {
	return EngineInstance().Locate(code)
}

// CalculateMovement routes a multi-leg movement synchronously.
func CalculateMovement(req *MovementRequest) (*MovementResult, error) {
	return EngineInstance().CalculateMovement(req)
}

// CalculateMovementContext routes a multi-leg movement with context support for provider I/O.
func CalculateMovementContext(ctx context.Context, req *MovementRequest) (*MovementResult, error) {
	return EngineInstance().CalculateMovementContext(ctx, req)
}

// CalculateMovementText parses legsText and routes the resulting movement synchronously.
func CalculateMovementText(
	legsText string,
	coordinates map[string]Coordinate,
	seaOptions *Options,
	resolver LocationResolver,
	cargoTonnes, cargoTeu *float64,
) (*MovementResult, error) {
	legs, err := ParseMovement(legsText)
	if err != nil {
		return nil, err
	}
	return calculateMovementFromLegs(legs, coordinates, seaOptions, resolver, cargoTonnes, cargoTeu)
}

// CalculateMovementPlan routes a fluent MovementPlan synchronously.
func CalculateMovementPlan(
	plan *MovementPlan,
	coordinates map[string]Coordinate,
	seaOptions *Options,
	resolver LocationResolver,
	cargoTonnes, cargoTeu *float64,
) (*MovementResult, error) {
	if plan == nil {
		return nil, argErrorf("movement plan cannot be nil")
	}
	if plan.Err() != nil {
		return nil, plan.Err()
	}
	return calculateMovementFromLegs(plan.Legs(), coordinates, seaOptions, resolver, cargoTonnes, cargoTeu)
}

func calculateMovementFromLegs(
	legs []*MovementLeg,
	coordinates map[string]Coordinate,
	seaOptions *Options,
	resolver LocationResolver,
	cargoTonnes, cargoTeu *float64,
) (*MovementResult, error) {
	req := NewMovementRequest(legs...)
	req.CargoTonnes = cargoTonnes
	req.CargoTeu = cargoTeu
	req.SeaOptions = seaOptions
	req.Resolver = resolver
	for code, coord := range coordinates {
		req.Coordinates[code] = coord
	}
	return EngineInstance().CalculateMovement(req)
}
