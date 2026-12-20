package traderouter

import "math"

// AStarFindPath computes the shortest path and distance in km between source and target
// node IDs using an admissible geodesic heuristic over precomputed unit vectors.
func AStarFindPath(
	graph *MaritimeGraph,
	source, target int,
	restrictions map[string]struct{},
) (float64, []Coordinate, error) {
	blockedMask, hasCustom := compileRestrictions(restrictions)
	var custom map[string]struct{}
	if hasCustom {
		custom = restrictions
	}
	return astarFindPathMasked(graph, source, target, blockedMask, custom)
}

func astarFindPathMasked(
	graph *MaritimeGraph,
	source, target int,
	blockedMask uint16,
	customRestrictions map[string]struct{},
) (float64, []Coordinate, error) {
	nodeCount := len(graph.nodeCoords)
	if uint(source) >= uint(nodeCount) {
		return 0, nil, rangeErrorf("source", "node ID must be between 0 and %d: %d", nodeCount-1, source)
	}
	if uint(target) >= uint(nodeCount) {
		return 0, nil, rangeErrorf("target", "node ID must be between 0 and %d: %d", nodeCount-1, target)
	}
	if !graph.isReadOnly {
		return 0, nil, opErrorf("graph index has not been built; call BuildIndex() first")
	}
	if source == target {
		return 0.0, []Coordinate{graph.nodeCoords[source]}, nil
	}

	b := acquireSearchBuffers(nodeCount)
	defer releaseSearchBuffers(b)

	gen := b.gen
	gScore := b.distF
	parent := b.parentF
	stamp := b.stampF
	closed := b.closed
	openSet := &b.queueF

	src := int32(source)
	dst := int32(target)
	coords := graph.nodeCoords
	vecs := graph.nodeVecs
	edges := graph.edges
	edgeOffsets := graph.edgeOffsets
	targetVec := vecs[dst]
	hScale := graph.haversineHeuristicScale
	hAlpha := graph.astarHeuristicAlpha
	hSlack := graph.astarHeuristicSlackKm
	hasCustomRestrictions := len(customRestrictions) > 0

	heuristic := func(node int32) float64 {
		d := unitVecDistanceKm(vecs[node], targetVec)
		h := hScale * d
		if h2 := hAlpha*d - hSlack; h2 > h {
			h = h2
		}
		return h
	}

	gScore[src] = 0.0
	stamp[src] = gen
	openSet.push(src, heuristic(src))

	for openSet.len() > 0 {
		current := openSet.pop().node
		if current == dst {
			length := 1
			for curr := dst; curr != src; curr = parent[curr] {
				length++
			}
			path := make([]Coordinate, length)
			idx := length - 1
			for curr := dst; ; curr = parent[curr] {
				path[idx] = coords[curr]
				idx--
				if curr == src {
					break
				}
			}
			return gScore[dst], path, nil
		}
		if closed[current] == gen {
			continue
		}
		closed[current] = gen

		currG := gScore[current]
		for i := edgeOffsets[current]; i < edgeOffsets[current+1]; i++ {
			e := edges[i]
			if blockedMask != 0 && e.passageMask&blockedMask != 0 {
				continue
			}
			if hasCustomRestrictions && e.Passage != "" {
				if _, blocked := customRestrictions[e.Passage]; blocked {
					continue
				}
			}
			neighbor := e.TargetNodeID
			tentativeG := currG + e.Weight
			if stamp[neighbor] != gen || tentativeG < gScore[neighbor] {
				gScore[neighbor] = tentativeG
				parent[neighbor] = current
				stamp[neighbor] = gen
				// Allow re-opening if a non-monotone rounding step yields a shorter path.
				closed[neighbor] = 0
				openSet.push(neighbor, tentativeG+heuristic(neighbor))
			}
		}
	}

	return math.Inf(1), nil, nil
}
