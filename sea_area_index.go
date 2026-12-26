package traderouter

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"sync"
)

const (
	// seaAreaMaxChordKm is the longest great-circle stretch approximated as a straight lon/lat chord.
	seaAreaMaxChordKm = 10.0
	// seaAreaCellDegrees is the square grid cell side length in degrees indexing polygon segments.
	seaAreaCellDegrees = 1.0
	// seaAreaMinVisitKm is the shortest stay in an area that is reported (1 mm). On a lane that runs
	// along a boundary, last-digit rounding alone can produce shorter ones.
	seaAreaMinVisitKm = 1e-6
)

type seaAreaInput struct {
	info  SeaAreaInfo
	rings [][]float64
}

type areaInterval struct {
	area    int
	enterKm float64
	exitKm  float64
}

type seaAreaIndex struct {
	areas  []SeaAreaInfo
	shapes []areaShape
}

var (
	defaultSeaAreaIndexOnce sync.Once
	defaultSeaAreaIndexVal  *seaAreaIndex
	defaultSeaAreaIndexErr  error
)

func getDefaultSeaAreaIndex() (*seaAreaIndex, error) {
	defaultSeaAreaIndexOnce.Do(func() {
		defaultSeaAreaIndexVal, defaultSeaAreaIndexErr = loadSeaAreaIndex()
	})
	return defaultSeaAreaIndexVal, defaultSeaAreaIndexErr
}

func newSeaAreaIndex(inputs []seaAreaInput) (*seaAreaIndex, error) {
	areas := make([]SeaAreaInfo, len(inputs))
	shapes := make([]areaShape, len(inputs))
	for i, in := range inputs {
		shape, err := newAreaShape(in.rings)
		if err != nil {
			return nil, err
		}
		areas[i] = in.info
		shapes[i] = shape
	}
	return &seaAreaIndex{areas: areas, shapes: shapes}, nil
}

type seaAreaWalk struct {
	inside    []bool
	known     []bool
	enteredKm []float64
	crossings []float64
	intervals []areaInterval
	byArea    []areaInterval
	merged    []areaInterval
	lastX     float64
}

func (w *seaAreaWalk) reset(numAreas int) {
	if len(w.inside) < numAreas {
		w.inside = make([]bool, numAreas)
		w.known = make([]bool, numAreas)
		w.enteredKm = make([]float64, numAreas)
	} else {
		clear(w.inside[:numAreas])
		clear(w.known[:numAreas])
		clear(w.enteredKm[:numAreas])
	}
	w.crossings = w.crossings[:0]
	w.intervals = w.intervals[:0]
	w.byArea = w.byArea[:0]
	w.merged = w.merged[:0]
	w.lastX = math.NaN()
}

var seaAreaWalkPool = sync.Pool{
	New: func() any {
		return &seaAreaWalk{
			crossings: make([]float64, 0, 16),
			intervals: make([]areaInterval, 0, 32),
			byArea:    make([]areaInterval, 0, 32),
			merged:    make([]areaInterval, 0, 32),
		}
	},
}

func (idx *seaAreaIndex) traverse(path []Coordinate) []SeaAreaTraversal {
	nAreas := len(idx.shapes)
	w := seaAreaWalkPool.Get().(*seaAreaWalk)
	w.reset(nAreas)
	defer seaAreaWalkPool.Put(w)

	var startKm float64
	for i := 1; i < len(path); i++ {
		from := path[i-1]
		to := path[i]
		segKm := distanceMetersUnchecked(from, to) * 0.001
		if segKm <= 0.0 {
			continue
		}
		clear(w.known[:nAreas])
		chords := int(math.Ceil(segKm / seaAreaMaxChordKm))
		if chords < 1 {
			chords = 1
		}
		var arc greatCircleArc
		if chords > 1 {
			arc = newGreatCircleArc(from, to)
		}
		cStartLon, cStartLat := from.Longitude, from.Latitude
		invChords := 1.0 / float64(chords)
		for k := 1; k <= chords; k++ {
			var cEndLon, cEndLat float64
			if k == chords {
				cEndLon, cEndLat = to.Longitude, to.Latitude
			} else {
				cEndLon, cEndLat = arc.pointAt(float64(k) * invChords)
			}
			km0 := startKm + segKm*float64(k-1)*invChords
			km1 := startKm + segKm*float64(k)*invChords
			idx.walkChord(w, cStartLon, cStartLat, cEndLon, cEndLat, km0, km1)
			cStartLon, cStartLat = cEndLon, cEndLat
		}
		startKm += segKm
	}

	for a := 0; a < nAreas; a++ {
		w.setInside(a, false, startKm)
	}

	merged := mergeSeaAreaIntervalsInto(w.intervals, w.byArea, w.merged)
	w.byArea = w.byArea[:0]
	w.merged = merged[:0]
	result := make([]SeaAreaTraversal, len(merged))
	for i, iv := range merged {
		info := idx.areas[iv.area]
		result[i] = SeaAreaTraversal{
			ID:       info.ID,
			Name:     info.Name,
			Wikidata: info.Wikidata,
			EnterKm:  iv.enterKm,
			ExitKm:   iv.exitKm,
		}
	}
	return result
}

func (idx *seaAreaIndex) walkChord(w *seaAreaWalk, lon0, lat0, lon1, lat1, km0, km1 float64) {
	x0 := (Coordinate{Longitude: lon0, Latitude: lat0}).WithNormalizedLongitude().Longitude
	x1 := x0 + normalizeLongitudeDelta(lon1-lon0)
	if x1 <= 180.0 && x1 >= -180.0 {
		idx.walkPiece(w, x0, lat0, x1, lat1, km0, km1)
		return
	}
	boundary := -180.0
	if x1 > 180.0 {
		boundary = 180.0
	}
	fraction := (boundary - x0) / (x1 - x0)
	latAt := lat0 + (lat1-lat0)*fraction
	kmAt := km0 + (km1-km0)*fraction
	idx.walkPiece(w, x0, lat0, boundary, latAt, km0, kmAt)
	shift := 360.0
	if boundary > 0 {
		shift = -360.0
	}
	idx.walkPiece(w, boundary+shift, latAt, x1+shift, lat1, kmAt, km1)
}

func (idx *seaAreaIndex) walkPiece(w *seaAreaWalk, x0, y0, x1, y1, km0, km1 float64) {
	if km1 <= km0 {
		return
	}
	if !(math.Abs(x0-w.lastX) <= 1e-9) {
		clear(w.known[:len(idx.shapes)])
	}
	w.lastX = x1

	minX, maxX := x0, x1
	if x1 < x0 {
		minX, maxX = x1, x0
	}
	minY, maxY := y0, y1
	if y1 < y0 {
		minY, maxY = y1, y0
	}

	for a := range idx.shapes {
		shape := &idx.shapes[a]
		if !shape.boundsOverlap(minX, minY, maxX, maxY) {
			w.setInside(a, false, km0)
			w.known[a] = true
			continue
		}
		w.crossings = w.crossings[:0]
		w.crossings = shape.addCrossings(x0, y0, x1, y1, w.crossings)
		if len(w.crossings) == 0 && w.known[a] {
			continue
		}
		w.crossings = append(w.crossings, 1.0)
		if len(w.crossings) > 1 {
			sort.Float64s(w.crossings)
		}
		start := 0.0
		dx := x1 - x0
		dy := y1 - y0
		dkm := km1 - km0
		for _, end := range w.crossings {
			if end <= start {
				continue
			}
			mid := (start + end) * 0.5
			inside := shape.contains(x0+dx*mid, y0+dy*mid)
			w.setInside(a, inside, km0+dkm*start)
			start = end
		}
		w.known[a] = true
	}
}

func (w *seaAreaWalk) setInside(area int, inside bool, km float64) {
	if w.inside[area] == inside {
		return
	}
	if inside {
		w.enteredKm[area] = km
	} else if km-w.enteredKm[area] >= seaAreaMinVisitKm {
		w.intervals = append(w.intervals, areaInterval{
			area:    area,
			enterKm: w.enteredKm[area],
			exitKm:  km,
		})
	}
	w.inside[area] = inside
}

func mergeSeaAreaIntervalsInto(intervals, byArea, merged []areaInterval) []areaInterval {
	if len(intervals) == 0 {
		return merged[:0]
	}
	byArea = append(byArea[:0], intervals...)
	slices.SortFunc(byArea, func(a, b areaInterval) int {
		if a.area != b.area {
			return cmp.Compare(a.area, b.area)
		}
		return cmp.Compare(a.enterKm, b.enterKm)
	})

	merged = merged[:0]
	for i := 0; i < len(byArea); {
		area := byArea[i].area
		j := i + 1
		for j < len(byArea) && byArea[j].area == area {
			j++
		}
		current := byArea[i]
		for k := i + 1; k < j; k++ {
			next := byArea[k]
			crossedOther := false
			for _, other := range intervals {
				if other.area != area && other.enterKm < next.enterKm && other.exitKm > current.exitKm {
					crossedOther = true
					break
				}
			}
			if !crossedOther {
				if next.exitKm > current.exitKm {
					current.exitKm = next.exitKm
				}
				continue
			}
			merged = append(merged, current)
			current = next
		}
		merged = append(merged, current)
		i = j
	}

	slices.SortFunc(merged, func(a, b areaInterval) int {
		if a.enterKm != b.enterKm {
			return cmp.Compare(a.enterKm, b.enterKm)
		}
		if a.exitKm != b.exitKm {
			return cmp.Compare(a.exitKm, b.exitKm)
		}
		return cmp.Compare(a.area, b.area)
	})
	return merged
}

type greatCircleArc struct {
	fx, fy, fz float64
	tx, ty, tz float64
	angle      float64
	sinAngle   float64
}

func newGreatCircleArc(from, to Coordinate) greatCircleArc {
	fx, fy, fz := toUnitVectorUnchecked(from)
	tx, ty, tz := toUnitVectorUnchecked(to)
	dot := fx*tx + fy*ty + fz*tz
	if dot < -1.0 {
		dot = -1.0
	} else if dot > 1.0 {
		dot = 1.0
	}
	angle := math.Acos(dot)
	return greatCircleArc{
		fx: fx, fy: fy, fz: fz,
		tx: tx, ty: ty, tz: tz,
		angle:    angle,
		sinAngle: math.Sin(angle),
	}
}

func (g greatCircleArc) pointAt(fraction float64) (float64, float64) {
	var a, b float64
	if g.sinAngle > 0 {
		a = math.Sin((1.0-fraction)*g.angle) / g.sinAngle
		b = math.Sin(fraction*g.angle) / g.sinAngle
	} else {
		a = 1.0 - fraction
		b = fraction
	}
	x := a*g.fx + b*g.tx
	y := a*g.fy + b*g.ty
	z := a*g.fz + b*g.tz
	return math.Atan2(y, x) * radToDeg, math.Atan2(z, math.Sqrt(x*x+y*y)) * radToDeg
}

type areaShape struct {
	x0, y0, x1, y1 []float64
	minX, minY     float64
	maxX, maxY     float64
	originX        float64
	originY        float64
	columns, rows  int
	cellOffsets    []int32
	cellSegments   []int32
}

func newAreaShape(rings [][]float64) (areaShape, error) {
	var x0, y0, x1, y1 []float64
	for _, ring := range rings {
		if len(ring) < 8 || len(ring)%2 != 0 {
			return areaShape{}, argErrorf("a sea-area ring needs at least four longitude, latitude pairs")
		}
		count := len(ring) / 2
		for i := 0; i < count; i++ {
			j := (i + 1) % count
			ax, ay := ring[2*i], ring[2*i+1]
			bx, by := ring[2*j], ring[2*j+1]
			if ax == bx && ay == by {
				continue
			}
			x0 = append(x0, ax)
			y0 = append(y0, ay)
			x1 = append(x1, bx)
			y1 = append(y1, by)
		}
	}
	if len(x0) == 0 {
		return areaShape{}, argErrorf("a sea area needs at least one ring")
	}

	minX, maxX := x0[0], x0[0]
	minY, maxY := y0[0], y0[0]
	for i := range x0 {
		if x0[i] < minX {
			minX = x0[i]
		}
		if x1[i] < minX {
			minX = x1[i]
		}
		if x0[i] > maxX {
			maxX = x0[i]
		}
		if x1[i] > maxX {
			maxX = x1[i]
		}
		if y0[i] < minY {
			minY = y0[i]
		}
		if y1[i] < minY {
			minY = y1[i]
		}
		if y0[i] > maxY {
			maxY = y0[i]
		}
		if y1[i] > maxY {
			maxY = y1[i]
		}
	}

	originX := math.Floor(minX/seaAreaCellDegrees) * seaAreaCellDegrees
	originY := math.Floor(minY/seaAreaCellDegrees) * seaAreaCellDegrees
	columns := int(math.Floor((maxX-originX)/seaAreaCellDegrees)) + 1
	rows := int(math.Floor((maxY-originY)/seaAreaCellDegrees)) + 1

	s := areaShape{
		x0: x0, y0: y0, x1: x1, y1: y1,
		minX: minX, minY: minY, maxX: maxX, maxY: maxY,
		originX: originX, originY: originY,
		columns: columns, rows: rows,
	}

	counts := make([]int32, columns*rows+1)
	s.forEachSegmentCell(func(cell, _ int) {
		counts[cell+1]++
	})
	for i := 1; i < len(counts); i++ {
		counts[i] += counts[i-1]
	}
	segments := make([]int32, counts[len(counts)-1])
	positions := make([]int32, len(counts))
	copy(positions, counts)
	s.forEachSegmentCell(func(cell, seg int) {
		p := positions[cell]
		positions[cell] = p + 1
		segments[p] = int32(seg)
	})
	s.cellOffsets = counts
	s.cellSegments = segments
	return s, nil
}

func (s *areaShape) boundsOverlap(minX, minY, maxX, maxY float64) bool {
	return maxX >= s.minX && minX <= s.maxX && maxY >= s.minY && minY <= s.maxY
}

func (s *areaShape) column(x float64) int {
	c := int(math.Floor((x - s.originX) / seaAreaCellDegrees))
	if c < 0 {
		return 0
	}
	if c >= s.columns {
		return s.columns - 1
	}
	return c
}

func (s *areaShape) row(y float64) int {
	r := int(math.Floor((y - s.originY) / seaAreaCellDegrees))
	if r < 0 {
		return 0
	}
	if r >= s.rows {
		return s.rows - 1
	}
	return r
}

func (s *areaShape) forEachSegmentCell(visit func(cell, seg int)) {
	for seg := range s.x0 {
		minX, maxX := s.x0[seg], s.x1[seg]
		if maxX < minX {
			minX, maxX = maxX, minX
		}
		minY, maxY := s.y0[seg], s.y1[seg]
		if maxY < minY {
			minY, maxY = maxY, minY
		}
		c0, c1 := s.column(minX), s.column(maxX)
		r0, r1 := s.row(minY), s.row(maxY)
		for row := r0; row <= r1; row++ {
			base := row * s.columns
			for col := c0; col <= c1; col++ {
				visit(base+col, seg)
			}
		}
	}
}

func (s *areaShape) contains(x, y float64) bool {
	if x < s.minX || x > s.maxX || y < s.minY || y > s.maxY {
		return false
	}
	row := s.row(y)
	base := row * s.columns
	inside := false
	for col := s.column(x); col < s.columns; col++ {
		cell := base + col
		for i := s.cellOffsets[cell]; i < s.cellOffsets[cell+1]; i++ {
			seg := s.cellSegments[i]
			sy0 := s.y0[seg]
			sy1 := s.y1[seg]
			if (sy0 > y) == (sy1 > y) {
				continue
			}
			crossingX := s.x0[seg] + (y-sy0)*(s.x1[seg]-s.x0[seg])/(sy1-sy0)
			if crossingX > x && s.column(crossingX) == col {
				inside = !inside
			}
		}
	}
	return inside
}

func (s *areaShape) addCrossings(x0, y0, x1, y1 float64, crossings []float64) []float64 {
	dx := x1 - x0
	dy := y1 - y0
	minX, maxX := x0, x1
	if x1 < x0 {
		minX, maxX = x1, x0
	}
	minY, maxY := y0, y1
	if y1 < y0 {
		minY, maxY = y1, y0
	}
	c0, c1 := s.column(minX), s.column(maxX)
	r0, r1 := s.row(minY), s.row(maxY)
	for row := r0; row <= r1; row++ {
		base := row * s.columns
		for col := c0; col <= c1; col++ {
			cell := base + col
			for i := s.cellOffsets[cell]; i < s.cellOffsets[cell+1]; i++ {
				seg := s.cellSegments[i]
				ex := s.x1[seg] - s.x0[seg]
				ey := s.y1[seg] - s.y0[seg]
				denom := dx*ey - dy*ex
				if denom == 0.0 {
					continue
				}
				qx := s.x0[seg] - x0
				qy := s.y0[seg] - y0
				along := (qx*ey - qy*ex) / denom
				onSeg := (qx*dy - qy*dx) / denom
				if along >= 0.0 && along <= 1.0 && onSeg >= 0.0 && onSeg <= 1.0 {
					crossings = append(crossings, along)
				}
			}
		}
	}
	return crossings
}
