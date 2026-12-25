package traderouter

import (
	"sort"
	"strings"
)

// AirportDatabase indexes UN/LOCODE entries that carry the airport function and a coordinate.
type AirportDatabase struct {
	airports []*UnLocode
	byCode   map[string]*UnLocode
	kdTree   *KDTree[*UnLocode]
}

// NewAirportDatabase constructs an AirportDatabase from entries, keeping airports with coordinates.
// Later duplicates replace earlier ones; non-airports or uncoordinated duplicates remove earlier entries.
func NewAirportDatabase(entries []*UnLocode) (*AirportDatabase, error) {
	byCode := make(map[string]*UnLocode)
	for i, e := range entries {
		if e == nil {
			return nil, argErrorf("airport entry %d cannot be nil", i)
		}
		key := strings.ToUpper(strings.TrimSpace(e.Code))
		if e.IsAirport() && e.Coordinate != nil {
			byCode[key] = e.clone()
		} else {
			delete(byCode, key)
		}
	}

	airports := make([]*UnLocode, 0, len(byCode))
	for _, e := range byCode {
		airports = append(airports, e)
	}
	sort.Slice(airports, func(i, j int) bool {
		return strings.ToUpper(strings.TrimSpace(airports[i].Code)) < strings.ToUpper(strings.TrimSpace(airports[j].Code))
	})

	// One KD-tree node per distinct position, holding the lowest code there.
	// Adding 0.0 folds -0.0 into 0.0.
	type posKey struct{ lon, lat float64 }
	seenPos := make(map[posKey]struct{}, len(airports))
	treeItems := make([]KDItem[*UnLocode], 0, len(airports))
	for _, a := range airports {
		c := *a.Coordinate
		pk := posKey{lon: c.Longitude + 0.0, lat: c.Latitude + 0.0}
		if _, exists := seenPos[pk]; exists {
			continue
		}
		seenPos[pk] = struct{}{}
		treeItems = append(treeItems, KDItem[*UnLocode]{Point: c, Value: a})
	}
	tree, err := NewKDTree(treeItems)
	if err != nil {
		return nil, err
	}
	return &AirportDatabase{
		airports: airports,
		byCode:   byCode,
		kdTree:   tree,
	}, nil
}

// AirportDatabaseFromUnLocodes builds an AirportDatabase from an existing UnLocodeDatabase.
func AirportDatabaseFromUnLocodes(db *UnLocodeDatabase) (*AirportDatabase, error) {
	if db == nil {
		return nil, argErrorf("unLocodes database cannot be nil")
	}
	return NewAirportDatabase(db.entries())
}

// Count returns the number of indexed airports.
func (db *AirportDatabase) Count() int {
	return len(db.airports)
}

// All returns copies of all indexed airports ordered by code.
func (db *AirportDatabase) All() []*UnLocode {
	out := make([]*UnLocode, len(db.airports))
	for i, a := range db.airports {
		out[i] = a.clone()
	}
	return out
}

// GetByCode looks up an airport by UN/LOCODE case-insensitively.
func (db *AirportDatabase) GetByCode(code string) (*UnLocode, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, argErrorf("airport code cannot be blank")
	}
	return db.byCode[strings.ToUpper(trimmed)].clone(), nil
}

// FindNearestAirport returns the airport closest to coord, or nil when empty.
// Among airports sharing a position, the lowest code is returned.
func (db *AirportDatabase) FindNearestAirport(coord Coordinate) (*UnLocode, error) {
	item, ok, err := db.kdTree.Query(coord)
	if err != nil || !ok {
		return nil, err
	}
	return item.Value.clone(), nil
}
