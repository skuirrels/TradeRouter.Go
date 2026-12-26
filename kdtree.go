package traderouter

import "math"

// KDItem holds a coordinate and associated payload stored in a KDTree.
type KDItem[T any] struct {
	Point Coordinate
	Value T
}

type kdGeomNode struct {
	x, y, z float64
	left    int32
	right   int32
}

type kdBuildEntry struct {
	vec   unitVec3
	index int32
}

type kdSearchFrame struct {
	deltaSq float64
	idx     int32
	axis    uint8
}

// KDTree is a balanced, flat-slice 3D KD-tree over unit-sphere coordinates.
// Search geometry is separated from payloads in pre-order DFS layout so nearest-neighbor
// queries touch compact 32-byte nodes with zero heap allocations and no recursion.
// It is safe for concurrent read queries after construction.
type KDTree[T any] struct {
	geom  []kdGeomNode
	items []KDItem[T]
}

// NewKDTree constructs a balanced spherical KD-tree from items.
func NewKDTree[T any](items []KDItem[T]) (*KDTree[T], error) {
	if len(items) == 0 {
		return &KDTree[T]{}, nil
	}
	entries := make([]kdBuildEntry, len(items))
	for i, item := range items {
		if err := item.Point.Validate(); err != nil {
			return nil, err
		}
		x, y, z := toUnitVectorUnchecked(item.Point)
		entries[i] = kdBuildEntry{
			vec:   unitVec3{x: x, y: y, z: z},
			index: int32(i),
		}
	}
	return buildKDTreeFromEntries(items, entries), nil
}

// newKDTreeWithVecs builds a KDTree reusing precomputed unit-sphere vectors for already-validated points.
func newKDTreeWithVecs[T any](items []KDItem[T], vecs []unitVec3) *KDTree[T] {
	if len(items) == 0 {
		return &KDTree[T]{}
	}
	entries := make([]kdBuildEntry, len(items))
	for i := range items {
		entries[i] = kdBuildEntry{
			vec:   vecs[i],
			index: int32(i),
		}
	}
	return buildKDTreeFromEntries(items, entries)
}

func buildKDTreeFromEntries[T any](srcItems []KDItem[T], entries []kdBuildEntry) *KDTree[T] {
	n := len(entries)
	geom := make([]kdGeomNode, n)
	items := make([]KDItem[T], n)
	var cursor int32
	buildKDPreOrder(srcItems, entries, geom, items, &cursor, 0)
	return &KDTree[T]{geom: geom, items: items}
}

func buildKDPreOrder[T any](
	srcItems []KDItem[T],
	entries []kdBuildEntry,
	geom []kdGeomNode,
	items []KDItem[T],
	cursor *int32,
	axis uint8,
) int32 {
	n := len(entries)
	if n == 0 {
		return -1
	}
	nodeIdx := *cursor
	*cursor = nodeIdx + 1
	if n == 1 {
		e := entries[0]
		geom[nodeIdx] = kdGeomNode{x: e.vec.x, y: e.vec.y, z: e.vec.z, left: -1, right: -1}
		items[nodeIdx] = srcItems[e.index]
		return nodeIdx
	}

	mid := n / 2
	nthElement(entries, mid, axis)
	e := entries[mid]
	nextAxis := axis + 1
	if nextAxis == 3 {
		nextAxis = 0
	}
	left := buildKDPreOrder(srcItems, entries[:mid], geom, items, cursor, nextAxis)
	right := buildKDPreOrder(srcItems, entries[mid+1:], geom, items, cursor, nextAxis)
	geom[nodeIdx] = kdGeomNode{x: e.vec.x, y: e.vec.y, z: e.vec.z, left: left, right: right}
	items[nodeIdx] = srcItems[e.index]
	return nodeIdx
}

// Count returns the number of entries in the tree.
func (t *KDTree[T]) Count() int {
	if t == nil {
		return 0
	}
	return len(t.geom)
}

// Query finds the geographically nearest neighbor to target.
// The boolean result is false when the tree is empty.
func (t *KDTree[T]) Query(target Coordinate) (KDItem[T], bool, error) {
	var zero KDItem[T]
	if err := target.Validate(); err != nil {
		return zero, false, err
	}
	if t == nil || len(t.geom) == 0 {
		return zero, false, nil
	}
	tx, ty, tz := toUnitVectorUnchecked(target)
	bestIdx := queryKDGeom(t.geom, tx, ty, tz)
	if bestIdx < 0 {
		return zero, false, nil
	}
	return t.items[bestIdx], true, nil
}

func (t *KDTree[T]) queryUnchecked(target Coordinate) (KDItem[T], bool) {
	var zero KDItem[T]
	if t == nil || len(t.geom) == 0 {
		return zero, false
	}
	tx, ty, tz := toUnitVectorUnchecked(target)
	bestIdx := queryKDGeom(t.geom, tx, ty, tz)
	if bestIdx < 0 {
		return zero, false
	}
	return t.items[bestIdx], true
}

// queryKDGeom performs an iterative, zero-allocation nearest-neighbor search over
// compact unit-sphere geometry nodes laid out in pre-order DFS order (root at index 0).
func queryKDGeom(geom []kdGeomNode, tx, ty, tz float64) int32 {
	var stack [64]kdSearchFrame
	sp := 0
	idx := int32(0)
	axis := uint8(0)
	bestIdx := int32(-1)
	bestDistSq := math.Inf(1)

	for {
		n := &geom[idx]
		dx := tx - n.x
		dy := ty - n.y
		dz := tz - n.z
		distSq := dx*dx + dy*dy + dz*dz
		if distSq < bestDistSq {
			bestDistSq = distSq
			bestIdx = idx
		}

		var delta float64
		var nextAxis uint8
		switch axis {
		case 0:
			delta = dx
			nextAxis = 1
		case 1:
			delta = dy
			nextAxis = 2
		default:
			delta = dz
			nextAxis = 0
		}

		near, far := n.right, n.left
		if delta < 0 {
			near, far = n.left, n.right
		}
		deltaSq := delta * delta

		if near >= 0 {
			if far >= 0 && deltaSq < bestDistSq {
				stack[sp] = kdSearchFrame{deltaSq: deltaSq, idx: far, axis: nextAxis}
				sp++
			}
			idx = near
			axis = nextAxis
			continue
		}
		if far >= 0 && deltaSq < bestDistSq {
			idx = far
			axis = nextAxis
			continue
		}

		found := false
		for sp > 0 {
			sp--
			frame := stack[sp]
			if frame.deltaSq < bestDistSq {
				idx = frame.idx
				axis = frame.axis
				found = true
				break
			}
		}
		if !found {
			return bestIdx
		}
	}
}

func kdEntryAxis(e *kdBuildEntry, axis uint8) float64 {
	switch axis {
	case 0:
		return e.vec.x
	case 1:
		return e.vec.y
	default:
		return e.vec.z
	}
}

// nthElement partitions slice so that slice[k] holds the element that would appear there
// in sorted order by axis, with no larger element before it and no smaller one after it.
//
// The order it leaves equal elements in decides which of several places at one position a nearest
// query returns, so changing the partition changes results.
func nthElement(slice []kdBuildEntry, k int, axis uint8) {
	lo, hi := 0, len(slice)-1
	// Many equal elements, such as points on one latitude, make this partition quadratic. Ordinary
	// data needs about three passes, so past the budget the rest goes to one that groups equals.
	budget := 16 * len(slice)
	for lo < hi {
		if budget -= hi - lo; budget < 0 {
			nthElementGrouped(slice[lo:hi+1], k-lo, axis)
			return
		}
		// Median-of-three pivot selection for O(N) expected build time even on sorted input.
		mid := lo + (hi-lo)/2
		if kdEntryAxis(&slice[mid], axis) < kdEntryAxis(&slice[lo], axis) {
			slice[lo], slice[mid] = slice[mid], slice[lo]
		}
		if kdEntryAxis(&slice[hi], axis) < kdEntryAxis(&slice[lo], axis) {
			slice[lo], slice[hi] = slice[hi], slice[lo]
		}
		if kdEntryAxis(&slice[mid], axis) < kdEntryAxis(&slice[hi], axis) {
			slice[mid], slice[hi] = slice[hi], slice[mid]
		}
		pivot := kdEntryAxis(&slice[hi], axis)

		store := lo
		for i := lo; i < hi; i++ {
			if kdEntryAxis(&slice[i], axis) < pivot {
				slice[store], slice[i] = slice[i], slice[store]
				store++
			}
		}
		slice[store], slice[hi] = slice[hi], slice[store]
		if store == k {
			return
		}
		if store < k {
			lo = store + 1
		} else {
			hi = store - 1
		}
	}
}

// nthElementGrouped is nthElement with elements equal to the pivot grouped in the middle, so it
// stays linear however many are equal.
func nthElementGrouped(slice []kdBuildEntry, k int, axis uint8) {
	lo, hi := 0, len(slice)-1
	for lo < hi {
		pivot := median3(
			kdEntryAxis(&slice[lo], axis),
			kdEntryAxis(&slice[lo+(hi-lo)/2], axis),
			kdEntryAxis(&slice[hi], axis))

		// Three-way partition: [lo,lt) < pivot, [lt,i) == pivot, (gt,hi] > pivot.
		lt, i, gt := lo, lo, hi
		for i <= gt {
			switch v := kdEntryAxis(&slice[i], axis); {
			case v < pivot:
				slice[lt], slice[i] = slice[i], slice[lt]
				lt++
				i++
			case v > pivot:
				slice[gt], slice[i] = slice[i], slice[gt]
				gt--
			default:
				i++
			}
		}
		switch {
		case k < lt:
			hi = lt - 1
		case k > gt:
			lo = gt + 1
		default:
			return
		}
	}
}

func median3(a, b, c float64) float64 {
	return max(min(a, b), min(max(a, b), c))
}
