package traderouter

import (
	"encoding/json"
	"strconv"
)

// jsonScan is a minimal, zero-reflection JSON scanner for the large embedded tuple datasets.
//
// The first failure is kept in err. After it, reads return zero values and loops stop, so callers
// check err once at the end.
type jsonScan struct {
	b   []byte
	i   int
	err error
}

// fail records err unless it is nil or an earlier failure is already recorded.
func (s *jsonScan) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

func (s *jsonScan) skipWS() {
	for s.i < len(s.b) {
		switch s.b[s.i] {
		case ' ', '\t', '\n', '\r':
			s.i++
		default:
			return
		}
	}
}

func (s *jsonScan) peek() byte {
	if s.i >= len(s.b) {
		return 0
	}
	return s.b[s.i]
}

func (s *jsonScan) expect(ch byte) {
	if s.err != nil {
		return
	}
	s.skipWS()
	if s.peek() != ch {
		s.fail(dataErrorf("expected '%c' at byte %d", ch, s.i))
		return
	}
	s.i++
}

// array calls element once for each element of the array at the cursor.
func (s *jsonScan) array(element func()) {
	s.list('[', ']', element)
}

// object calls member with each key of the object at the cursor; member must consume the value.
func (s *jsonScan) object(member func(key string)) {
	s.list('{', '}', func() {
		key := s.readString()
		s.expect(':')
		if s.err == nil {
			member(key)
		}
	})
}

func (s *jsonScan) list(open, closing byte, item func()) {
	s.expect(open)
	s.skipWS()
	if s.err == nil && s.peek() == closing {
		s.i++
		return
	}
	for s.err == nil {
		item()
		s.skipWS()
		if s.err == nil && s.peek() == ',' {
			s.i++
			continue
		}
		s.expect(closing)
		return
	}
}

func (s *jsonScan) readString() string {
	if s.err != nil {
		return ""
	}
	s.skipWS()
	start := s.i
	if s.peek() != '"' {
		s.fail(dataErrorf("expected string at byte %d", start))
		return ""
	}
	escaped := false
	for s.i++; s.i < len(s.b); s.i++ {
		switch s.b[s.i] {
		case '\\':
			escaped = true
			s.i++
		case '"':
			s.i++
			if !escaped {
				return string(s.b[start+1 : s.i-1])
			}
			var out string
			s.fail(json.Unmarshal(s.b[start:s.i], &out))
			return out
		}
	}
	s.fail(dataErrorf("unterminated string at byte %d", start))
	return ""
}

// literal consumes text if it is next.
func (s *jsonScan) literal(text string) bool {
	if s.err != nil {
		return false
	}
	s.skipWS()
	end := s.i + len(text)
	if end > len(s.b) || string(s.b[s.i:end]) != text {
		return false
	}
	s.i = end
	return true
}

// readNullableString returns "" for null.
func (s *jsonScan) readNullableString() string {
	if s.literal("null") {
		return ""
	}
	return s.readString()
}

func (s *jsonScan) readNumberToken() []byte {
	if s.err != nil {
		return nil
	}
	s.skipWS()
	start := s.i
	for s.i < len(s.b) {
		c := s.b[s.i]
		if (c < '0' || c > '9') && c != '-' && c != '+' && c != '.' && c != 'e' && c != 'E' {
			break
		}
		s.i++
	}
	if s.i == start {
		s.fail(dataErrorf("expected number at byte %d", start))
	}
	return s.b[start:s.i]
}

func (s *jsonScan) readInt64() int64 {
	token := s.readNumberToken()
	if s.err != nil {
		return 0
	}
	v, err := strconv.ParseInt(string(token), 10, 64)
	s.fail(err)
	return v
}

func (s *jsonScan) readInt() int {
	return int(s.readInt64())
}

func (s *jsonScan) readFloat64() float64 {
	token := s.readNumberToken()
	if s.err != nil {
		return 0
	}
	v, err := strconv.ParseFloat(string(token), 64)
	s.fail(err)
	return v
}

func (s *jsonScan) readNullableFloat64() (value float64, ok bool) {
	if s.literal("null") {
		return 0, false
	}
	value = s.readFloat64()
	return value, s.err == nil
}

// readLonLat reads a [lon,lat] pair.
func (s *jsonScan) readLonLat() (lon, lat float64) {
	s.expect('[')
	lon = s.readFloat64()
	s.expect(',')
	lat = s.readFloat64()
	s.expect(']')
	return lon, lat
}

// node reads a [lon,lat] pair and adds it to graph.
func (s *jsonScan) node(graph *MaritimeGraph) {
	lon, lat := s.readLonLat()
	if s.err == nil {
		_, err := graph.AddNode(Coordinate{Longitude: lon, Latitude: lat})
		s.fail(err)
	}
}

func (s *jsonScan) skipValue() {
	s.skipWS()
	switch s.peek() {
	case '"':
		s.readString()
	case '{':
		s.object(func(string) { s.skipValue() })
	case '[':
		s.array(s.skipValue)
	default:
		if !s.literal("true") && !s.literal("false") && !s.literal("null") {
			s.readNumberToken()
		}
	}
}
