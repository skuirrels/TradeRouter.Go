package traderouter

import "strings"

// LocationFunctions is a bitmask of transport functions flagged in the UNECE UN/LOCODE list.
type LocationFunctions uint16

const (
	FuncNone           LocationFunctions = 0
	FuncSeaPort        LocationFunctions = 1
	FuncRailTerminal   LocationFunctions = 2
	FuncRoadTerminal   LocationFunctions = 4
	FuncAirport        LocationFunctions = 8
	FuncPostalExchange LocationFunctions = 16
	FuncMultimodal     LocationFunctions = 32
	FuncFixedTransport LocationFunctions = 64
	FuncBorderCrossing LocationFunctions = 128

	allLocationFunctions = FuncSeaPort | FuncRailTerminal | FuncRoadTerminal |
		FuncAirport | FuncPostalExchange | FuncMultimodal | FuncFixedTransport | FuncBorderCrossing
)

// UnLocode represents a single UNECE UN/LOCODE entry, optionally enriched with an attributed coordinate.
type UnLocode struct {
	Code             string
	Name             string
	Coordinate       *Coordinate
	Functions        LocationFunctions
	CoordinateSource string
}

// Country returns the two-letter ISO country code prefix of Code.
func (u *UnLocode) Country() string {
	if len(u.Code) >= 2 {
		return u.Code[:2]
	}
	return u.Code
}

// clone returns a copy of u that shares no mutable state with it, or nil when u is nil.
func (u *UnLocode) clone() *UnLocode {
	if u == nil {
		return nil
	}
	c := *u
	if u.Coordinate != nil {
		coord := *u.Coordinate
		c.Coordinate = &coord
	}
	return &c
}

// IsSeaPort reports whether the entry carries the sea-port function.
func (u *UnLocode) IsSeaPort() bool {
	return u != nil && u.Functions&FuncSeaPort != 0
}

// IsAirport reports whether the entry carries the airport function.
func (u *UnLocode) IsAirport() bool {
	return u != nil && u.Functions&FuncAirport != 0
}

// UnLocodeDatabase provides case-insensitive lookup over UN/LOCODE entries.
// It is immutable: entries are copied in, and GetByCode returns independent copies.
type UnLocodeDatabase struct {
	byCode               map[string]*UnLocode
	countWithCoordinates int
}

// NewUnLocodeDatabase builds a lookup index over entries. Later duplicates replace earlier ones.
func NewUnLocodeDatabase(entries []*UnLocode) *UnLocodeDatabase {
	owned := make([]*UnLocode, len(entries))
	for i, e := range entries {
		owned[i] = e.clone()
	}
	return newUnLocodeDatabaseOwning(owned)
}

// newUnLocodeDatabaseOwning indexes entries without copying them. The caller must not retain them.
func newUnLocodeDatabaseOwning(entries []*UnLocode) *UnLocodeDatabase {
	byCode := make(map[string]*UnLocode, len(entries))
	for _, e := range entries {
		if e == nil {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(e.Code))
		byCode[key] = e
	}
	withCoord := 0
	for _, e := range byCode {
		if e.Coordinate != nil {
			withCoord++
		}
	}
	return &UnLocodeDatabase{
		byCode:               byCode,
		countWithCoordinates: withCoord,
	}
}

// Count returns the total number of unique UN/LOCODE entries.
func (db *UnLocodeDatabase) Count() int {
	return len(db.byCode)
}

// CountWithCoordinates returns the number of entries that carry coordinates.
func (db *UnLocodeDatabase) CountWithCoordinates() int {
	return db.countWithCoordinates
}

// GetByCode returns a copy of the entry for code (case-insensitive), or nil if absent.
func (db *UnLocodeDatabase) GetByCode(code string) *UnLocode {
	return db.lookup(code).clone()
}

// lookup returns the live entry for code; callers must not modify or expose it.
func (db *UnLocodeDatabase) lookup(code string) *UnLocode {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil
	}
	return db.byCode[strings.ToUpper(trimmed)]
}

func (db *UnLocodeDatabase) entries() []*UnLocode {
	out := make([]*UnLocode, 0, len(db.byCode))
	for _, e := range db.byCode {
		out = append(out, e)
	}
	return out
}
