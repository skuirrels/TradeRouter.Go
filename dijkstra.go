package traderouter

import "math"

// BidirectionalDijkstraFindPath computes the shortest path and distance in km between
// source and target node IDs, skipping edges whose passage is in restrictions.
func BidirectionalDijkstraFindPath(
	graph *MaritimeGraph,
	source, target int,
	restrictions map[string]struct{},
) (float64, []Coordinate, error) {
	blockedMask, hasCustom := compileRestrictions(restrictions)
	var custom map[string]struct{}
	if hasCustom {
		custom = restrictions
	}
	return bidirectionalDijkstraFindPathMasked(graph, source, target, blockedMask, custom)
}

func bidirectionalDijkstraFindPathMasked(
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
	distF := b.distF
	distB := b.distB
	parentF := b.parentF
	parentB := b.parentB
	stampF := b.stampF
	stampB := b.stampB
	queueF := &b.queueF
	queueB := &b.queueB

	src := int32(source)
	dst := int32(target)

	distF[src] = 0.0
	stampF[src] = gen
	queueF.push(src, 0.0)

	distB[dst] = 0.0
	stampB[dst] = gen
	queueB.push(dst, 0.0)

	edges := graph.edges
	edgeOffsets := graph.edgeOffsets
	inEdges := graph.incomingEdges
	inOffsets := graph.incomingEdgeOffsets
	hasCustomRestrictions := len(customRestrictions) > 0

	bestDist := math.Inf(1)
	meetNode := int32(-1)

	for queueF.len() > 0 && queueB.len() > 0 {
		minF := queueF.peekPrio()
		minB := queueB.peekPrio()
		if minF+minB >= bestDist {
			break
		}

		if minF <= minB {
			top := queueF.pop()
			u := top.node
			if top.prio > distF[u] {
				continue
			}
			dU := distF[u]
			for i := edgeOffsets[u]; i < edgeOffsets[u+1]; i++ {
				e := edges[i]
				if blockedMask != 0 && e.passageMask&blockedMask != 0 {
					continue
				}
				if hasCustomRestrictions && e.Passage != "" {
					if _, blocked := customRestrictions[e.Passage]; blocked {
						continue
					}
				}
				v := e.TargetNodeID
				cost := dU + e.Weight
				if stampF[v] != gen || cost < distF[v] {
					distF[v] = cost
					parentF[v] = u
					stampF[v] = gen
					queueF.push(v, cost)
					if stampB[v] == gen {
						if total := cost + distB[v]; total < bestDist {
							bestDist = total
							meetNode = v
						}
					}
				}
			}
		} else {
			top := queueB.pop()
			u := top.node
			if top.prio > distB[u] {
				continue
			}
			dU := distB[u]
			for i := inOffsets[u]; i < inOffsets[u+1]; i++ {
				e := inEdges[i]
				if blockedMask != 0 && e.passageMask&blockedMask != 0 {
					continue
				}
				if hasCustomRestrictions && e.Passage != "" {
					if _, blocked := customRestrictions[e.Passage]; blocked {
						continue
					}
				}
				v := e.TargetNodeID
				cost := dU + e.Weight
				if stampB[v] != gen || cost < distB[v] {
					distB[v] = cost
					parentB[v] = u
					stampB[v] = gen
					queueB.push(v, cost)
					if stampF[v] == gen {
						if total := distF[v] + cost; total < bestDist {
							bestDist = total
							meetNode = v
						}
					}
				}
			}
		}
	}

	if meetNode < 0 || math.IsInf(bestDist, 1) {
		return math.Inf(1), nil, nil
	}

	fwdLen := 1
	for curr := meetNode; curr != src; curr = parentF[curr] {
		fwdLen++
	}
	bwdLen := 0
	for curr := meetNode; curr != dst; curr = parentB[curr] {
		bwdLen++
	}

	coords := graph.nodeCoords
	path := make([]Coordinate, fwdLen+bwdLen)
	idx := fwdLen - 1
	for curr := meetNode; ; curr = parentF[curr] {
		path[idx] = coords[curr]
		idx--
		if curr == src {
			break
		}
	}
	idx = fwdLen
	for curr := meetNode; curr != dst; {
		curr = parentB[curr]
		path[idx] = coords[curr]
		idx++
	}
	return bestDist, path, nil
}
