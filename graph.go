package traderouter

import (
	"math"
	"slices"
	"strings"
)

// GraphEdge represents a directed edge in a MaritimeGraph (or rail graph).
type GraphEdge struct {
	TargetNodeID int32
	Weight       float64
	Passage      string
	passageMask  uint16
}

type edgePair struct {
	u, v int32
}

type unitVec3 struct {
	x, y, z float64
}

func unitVecDistanceKm(a, b unitVec3) float64 {
	dx := a.x - b.x
	dy := a.y - b.y
	dz := a.z - b.z
	cSq := dx*dx + dy*dy + dz*dz
	if cSq <= 0 {
		return 0
	}
	if cSq >= 4.0 {
		return earthRadiusKm * math.Pi
	}
	return earthRadiusKm * 2.0 * math.Asin(0.5*math.Sqrt(cSq))
}

const astarDefaultAlpha = 0.995

// MaritimeGraph is an in-memory directed navigation graph backed by forward and
// reverse compressed sparse row (CSR) arrays and a flat spherical 3D KD-tree.
// Build it sequentially, call BuildIndex to freeze it, then query concurrently.
type MaritimeGraph struct {
	nodeCoords   []Coordinate
	nodeVecs     []unitVec3
	coordToID    map[Coordinate]int32
	adjacency    [][]GraphEdge
	edgePassages map[edgePair]string

	edgeOffsets         []int32
	edges               []GraphEdge
	incomingEdgeOffsets []int32
	incomingEdges       []GraphEdge
	kdTree              *KDTree[int]

	haversineHeuristicScale float64
	astarHeuristicAlpha     float64
	astarHeuristicSlackKm   float64
	isReadOnly              bool
}

// NewMaritimeGraph creates an empty mutable MaritimeGraph.
func NewMaritimeGraph() *MaritimeGraph {
	return &MaritimeGraph{
		coordToID:    make(map[Coordinate]int32),
		edgePassages: make(map[edgePair]string),
	}
}

func newMaritimeGraphSized(nodeCap int) *MaritimeGraph {
	return &MaritimeGraph{
		nodeCoords:   make([]Coordinate, 0, nodeCap),
		coordToID:    make(map[Coordinate]int32, nodeCap),
		adjacency:    make([][]GraphEdge, 0, nodeCap),
		edgePassages: make(map[edgePair]string, nodeCap*3),
	}
}

// IsReadOnly reports whether BuildIndex has frozen the graph for concurrent queries.
func (g *MaritimeGraph) IsReadOnly() bool {
	return g != nil && g.isReadOnly
}

// HaversineHeuristicScale returns the scale factor applied to the A* geodesic heuristic
// so it remains admissible for graphs with custom edge weights below great-circle distance.
func (g *MaritimeGraph) HaversineHeuristicScale() float64 {
	return g.haversineHeuristicScale
}

// NodeCount returns the number of nodes in the graph.
func (g *MaritimeGraph) NodeCount() int {
	return len(g.nodeCoords)
}

// EdgeCount returns the number of directed edges in the graph.
func (g *MaritimeGraph) EdgeCount() int {
	if g.edges != nil {
		return len(g.edges)
	}
	total := 0
	for _, list := range g.adjacency {
		total += len(list)
	}
	return total
}

// GetCoordinate returns the coordinate for nodeID.
func (g *MaritimeGraph) GetCoordinate(nodeID int) (Coordinate, error) {
	if uint(nodeID) >= uint(len(g.nodeCoords)) {
		return Coordinate{}, rangeErrorf("nodeID", "node ID must be between 0 and %d: %d", len(g.nodeCoords)-1, nodeID)
	}
	return g.nodeCoords[nodeID], nil
}

// GetEdges returns a copy of the outgoing edges for nodeID.
func (g *MaritimeGraph) GetEdges(nodeID int) ([]GraphEdge, error) {
	if uint(nodeID) >= uint(len(g.nodeCoords)) {
		return nil, rangeErrorf("nodeID", "node ID must be between 0 and %d: %d", len(g.nodeCoords)-1, nodeID)
	}
	if g.edges != nil && g.edgeOffsets != nil {
		return slices.Clone(g.edges[g.edgeOffsets[nodeID]:g.edgeOffsets[nodeID+1]]), nil
	}
	return slices.Clone(g.adjacency[nodeID]), nil
}

// GetIncomingEdges returns a copy of the incoming edges for nodeID. Each returned TargetNodeID is the predecessor node.
func (g *MaritimeGraph) GetIncomingEdges(nodeID int) ([]GraphEdge, error) {
	if uint(nodeID) >= uint(len(g.nodeCoords)) {
		return nil, rangeErrorf("nodeID", "node ID must be between 0 and %d: %d", len(g.nodeCoords)-1, nodeID)
	}
	if g.incomingEdges == nil || g.incomingEdgeOffsets == nil {
		return nil, opErrorf("graph index has not been built; call BuildIndex() first")
	}
	return slices.Clone(g.incomingEdges[g.incomingEdgeOffsets[nodeID]:g.incomingEdgeOffsets[nodeID+1]]), nil
}

// GetPassage returns the passage or owner label for edge (u, v), or empty string if none.
func (g *MaritimeGraph) GetPassage(u, v int) string {
	return g.edgePassages[edgePair{int32(u), int32(v)}]
}

// GetPassageByCoord returns the passage or owner label between two coordinates, or empty string if none.
func (g *MaritimeGraph) GetPassageByCoord(u, v Coordinate) string {
	uID, okU := g.coordToID[u]
	if !okU {
		return ""
	}
	vID, okV := g.coordToID[v]
	if !okV {
		return ""
	}
	return g.edgePassages[edgePair{uID, vID}]
}

// AddNode inserts a node at coord and returns its integer ID.
func (g *MaritimeGraph) AddNode(coord Coordinate) (int, error) {
	if g.isReadOnly {
		return 0, opErrorf("the graph is read-only after BuildIndex(). Build a new graph to change its nodes or edges")
	}
	if err := coord.Validate(); err != nil {
		return 0, err
	}
	if _, exists := g.coordToID[coord]; exists {
		return 0, argErrorf("a graph node already exists at %s", coord)
	}
	id := int32(len(g.nodeCoords))
	g.nodeCoords = append(g.nodeCoords, coord)
	g.coordToID[coord] = id
	g.adjacency = append(g.adjacency, nil)
	return int(id), nil
}

// GetOrAddNode returns the existing node ID at coord or inserts a new node.
func (g *MaritimeGraph) GetOrAddNode(coord Coordinate) (int, error) {
	if g.isReadOnly {
		return 0, opErrorf("the graph is read-only after BuildIndex(). Build a new graph to change its nodes or edges")
	}
	if err := coord.Validate(); err != nil {
		return 0, err
	}
	if id, exists := g.coordToID[coord]; exists {
		return int(id), nil
	}
	return g.AddNode(coord)
}

// AddDirectedEdge adds a directed edge uID -> vID with non-negative finite weight and optional passage tag.
func (g *MaritimeGraph) AddDirectedEdge(uID, vID int, weight float64, passage string) error {
	if g.isReadOnly {
		return opErrorf("the graph is read-only after BuildIndex(). Build a new graph to change its nodes or edges")
	}
	if uint(uID) >= uint(len(g.nodeCoords)) {
		return rangeErrorf("uID", "node ID must be between 0 and %d: %d", len(g.nodeCoords)-1, uID)
	}
	if uint(vID) >= uint(len(g.nodeCoords)) {
		return rangeErrorf("vID", "node ID must be between 0 and %d: %d", len(g.nodeCoords)-1, vID)
	}
	if math.IsNaN(weight) || math.IsInf(weight, 0) || weight < 0 {
		return rangeErrorf("weight", "edge weight must be finite and non-negative: %v", weight)
	}
	var mask uint16
	if passage != "" {
		mask = passageBit(passage)
	}
	g.adjacency[uID] = append(g.adjacency[uID], GraphEdge{
		TargetNodeID: int32(vID),
		Weight:       weight,
		Passage:      passage,
		passageMask:  mask,
	})
	g.edgePassages[edgePair{int32(uID), int32(vID)}] = passage
	return nil
}

// AddEdge adds an undirected edge between u and v with optional explicit weight (nil computes rounded Haversine km).
func (g *MaritimeGraph) AddEdge(u, v Coordinate, weight *float64, passage string) error {
	if g.isReadOnly {
		return opErrorf("the graph is read-only after BuildIndex(). Build a new graph to change its nodes or edges")
	}
	uID, err := g.GetOrAddNode(u)
	if err != nil {
		return err
	}
	vID, err := g.GetOrAddNode(v)
	if err != nil {
		return err
	}
	var w float64
	if weight != nil {
		w = *weight
	} else {
		w = roundAwayFromZero(distanceKmUnchecked(u, v), 1)
	}
	if err := g.AddDirectedEdge(uID, vID, w, passage); err != nil {
		return err
	}
	return g.AddDirectedEdge(vID, uID, w, passage)
}

// BuildIndex flattens adjacency lists into CSR arrays, builds the spherical KD-tree,
// computes the admissible A* heuristic scale, and freezes the graph.
func (g *MaritimeGraph) BuildIndex() error {
	if g.isReadOnly {
		return nil
	}
	nodeCount := len(g.nodeCoords)
	offsets := make([]int32, nodeCount+1)
	for i := 0; i < nodeCount; i++ {
		offsets[i+1] = offsets[i] + int32(len(g.adjacency[i]))
	}
	totalEdges := offsets[nodeCount]
	edges := make([]GraphEdge, totalEdges)
	incomingCounts := make([]int32, nodeCount)
	for i := 0; i < nodeCount; i++ {
		copy(edges[offsets[i]:offsets[i+1]], g.adjacency[i])
		for _, e := range g.adjacency[i] {
			incomingCounts[e.TargetNodeID]++
		}
	}

	incomingOffsets := make([]int32, nodeCount+1)
	for i := 0; i < nodeCount; i++ {
		incomingOffsets[i+1] = incomingOffsets[i] + incomingCounts[i]
	}
	incomingEdges := make([]GraphEdge, totalEdges)
	incomingPos := make([]int32, len(incomingOffsets))
	copy(incomingPos, incomingOffsets)

	nodeVecs := make([]unitVec3, nodeCount)
	items := make([]KDItem[int], nodeCount)
	for i := 0; i < nodeCount; i++ {
		c := g.nodeCoords[i]
		x, y, z := toUnitVectorUnchecked(c)
		nodeVecs[i] = unitVec3{x: x, y: y, z: z}
		items[i] = KDItem[int]{Point: c, Value: i}
	}

	heuristicScale := 1.0
	var slackSum float64
	for src := 0; src < nodeCount; src++ {
		srcCoord := g.nodeCoords[src]
		srcVec := nodeVecs[src]
		var maxDeficit float64
		for _, e := range g.adjacency[src] {
			dst := e.TargetNodeID
			p := incomingPos[dst]
			incomingPos[dst] = p + 1
			incomingEdges[p] = GraphEdge{
				TargetNodeID: int32(src),
				Weight:       e.Weight,
				Passage:      e.Passage,
				passageMask:  e.passageMask,
			}
			direct := distanceKmUnchecked(srcCoord, g.nodeCoords[dst])
			if direct > 0 {
				if ratio := e.Weight / direct; ratio < heuristicScale {
					heuristicScale = ratio
				}
			}
			vecDist := unitVecDistanceKm(srcVec, nodeVecs[dst])
			if deficit := astarDefaultAlpha*vecDist - e.Weight; deficit > maxDeficit {
				maxDeficit = deficit
			}
		}
		slackSum += maxDeficit
	}

	tree := newKDTreeWithVecs(items, nodeVecs)

	if heuristicScale < 0 {
		heuristicScale = 0
	} else if heuristicScale > 1 {
		heuristicScale = 1
	}

	g.nodeVecs = nodeVecs
	g.edgeOffsets = offsets
	g.edges = edges
	g.incomingEdgeOffsets = incomingOffsets
	g.incomingEdges = incomingEdges
	g.adjacency = nil // release builder memory
	g.kdTree = tree
	g.haversineHeuristicScale = heuristicScale
	g.astarHeuristicAlpha = astarDefaultAlpha
	g.astarHeuristicSlackKm = slackSum*(1.0+1e-9) + 1e-6
	g.isReadOnly = true
	return nil
}

// FindNearestNode returns the ID of the graph node closest to coord.
func (g *MaritimeGraph) FindNearestNode(coord Coordinate) (int, error) {
	if g.kdTree == nil {
		return 0, opErrorf("graph index has not been built; call BuildIndex() first")
	}
	item, ok, err := g.kdTree.Query(coord)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, opErrorf("no nodes in maritime graph")
	}
	return item.Value, nil
}

// ShortestPath finds the shortest path on the graph between origin and destination,
// avoiding passages listed in restrictions. algorithm must be "" / "dijkstra" or "astar".
func (g *MaritimeGraph) ShortestPath(
	origin, destination Coordinate,
	restrictions map[string]struct{},
	algorithm string,
) (float64, []Coordinate, error) {
	blockedMask, hasCustom := compileRestrictions(restrictions)
	var custom map[string]struct{}
	if hasCustom {
		custom = restrictions
	}
	return g.shortestPathMasked(origin, destination, blockedMask, custom, algorithm)
}

func (g *MaritimeGraph) shortestPathMasked(
	origin, destination Coordinate,
	blockedMask uint16,
	customRestrictions map[string]struct{},
	algorithm string,
) (float64, []Coordinate, error) {
	if !g.isReadOnly {
		return 0, nil, opErrorf("graph index has not been built; call BuildIndex() first")
	}
	originID, err := g.FindNearestNode(origin)
	if err != nil {
		return 0, nil, err
	}
	destID, err := g.FindNearestNode(destination)
	if err != nil {
		return 0, nil, err
	}
	if originID == destID {
		return 0, []Coordinate{g.nodeCoords[originID]}, nil
	}
	alg := algorithm
	if alg == "" {
		alg = "dijkstra"
	}
	switch {
	case strings.EqualFold(alg, "astar"):
		return astarFindPathMasked(g, originID, destID, blockedMask, customRestrictions)
	case strings.EqualFold(alg, "dijkstra"):
		return bidirectionalDijkstraFindPathMasked(g, originID, destID, blockedMask, customRestrictions)
	default:
		return 0, nil, argErrorf("Unknown pathfinding algorithm '%s'. Expected 'dijkstra' or 'astar'.", algorithm)
	}
}

func compileRestrictions(restrictions map[string]struct{}) (uint16, bool) {
	if len(restrictions) == 0 {
		return 0, false
	}
	var blockedMask uint16
	hasCustom := false
	for r := range restrictions {
		bit := passageBit(r)
		if bit == 0 {
			hasCustom = true
		} else {
			blockedMask |= bit
		}
	}
	return blockedMask, hasCustom
}
