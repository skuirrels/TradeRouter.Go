package traderouter

import (
	"math"
	"sync"
)

type heapEntry struct {
	node int32
	prio float64
}

// minHeap4 is a cache-friendly 4-ary min-heap over (node, priority) pairs.
// It performs zero interface boxing and retains capacity across pooled queries.
type minHeap4 struct {
	items []heapEntry
}

func (h *minHeap4) reset() {
	h.items = h.items[:0]
}

func (h *minHeap4) len() int {
	return len(h.items)
}

func (h *minHeap4) peekPrio() float64 {
	return h.items[0].prio
}

func (h *minHeap4) push(node int32, prio float64) {
	idx := len(h.items)
	h.items = append(h.items, heapEntry{node: node, prio: prio})
	for idx > 0 {
		parent := (idx - 1) >> 2
		if h.items[parent].prio <= prio {
			break
		}
		h.items[idx] = h.items[parent]
		idx = parent
	}
	h.items[idx] = heapEntry{node: node, prio: prio}
}

func (h *minHeap4) pop() heapEntry {
	items := h.items
	top := items[0]
	lastIdx := len(items) - 1
	last := items[lastIdx]
	items = items[:lastIdx]
	h.items = items

	n := len(items)
	if n == 0 {
		return top
	}

	idx := 0
	for {
		firstChild := (idx << 2) + 1
		if firstChild >= n {
			break
		}
		minChild := firstChild
		minPrio := items[firstChild].prio

		end := firstChild + 4
		if end > n {
			end = n
		}
		for c := firstChild + 1; c < end; c++ {
			if items[c].prio < minPrio {
				minPrio = items[c].prio
				minChild = c
			}
		}
		if last.prio <= minPrio {
			break
		}
		items[idx] = items[minChild]
		idx = minChild
	}
	items[idx] = last
	return top
}

// searchBuffers holds pooled per-query scratch arrays keyed by a monotonically
// increasing generation stamp, eliminating per-query map allocations and memclr.
type searchBuffers struct {
	gen     int32
	distF   []float64
	distB   []float64
	parentF []int32
	parentB []int32
	stampF  []int32
	stampB  []int32
	closed  []int32
	queueF  minHeap4
	queueB  minHeap4
}

var searchBufferPool = sync.Pool{
	New: func() any {
		return &searchBuffers{
			queueF: minHeap4{items: make([]heapEntry, 0, 256)},
			queueB: minHeap4{items: make([]heapEntry, 0, 256)},
		}
	},
}

func acquireSearchBuffers(nodeCount int) *searchBuffers {
	b := searchBufferPool.Get().(*searchBuffers)
	if len(b.distF) < nodeCount {
		b.distF = make([]float64, nodeCount)
		b.distB = make([]float64, nodeCount)
		b.parentF = make([]int32, nodeCount)
		b.parentB = make([]int32, nodeCount)
		b.stampF = make([]int32, nodeCount)
		b.stampB = make([]int32, nodeCount)
		b.closed = make([]int32, nodeCount)
		b.gen = 0
	}
	if b.gen == math.MaxInt32 {
		clear(b.stampF)
		clear(b.stampB)
		clear(b.closed)
		b.gen = 0
	}
	b.gen++
	b.queueF.reset()
	b.queueB.reset()
	return b
}

func releaseSearchBuffers(b *searchBuffers) {
	searchBufferPool.Put(b)
}
