package traderouter

import "strings"

// RailHub represents a freight intermodal rail terminal (TOFC/COFC).
type RailHub struct {
	ID         string
	Name       string
	Country    string
	Code       string
	City       string
	State      string
	Railroads  string
	Coordinate Coordinate
}

// clone returns a copy of h, or nil when h is nil.
func (h *RailHub) clone() *RailHub {
	if h == nil {
		return nil
	}
	c := *h
	return &c
}

func cloneRailHubs(hubs []*RailHub) []*RailHub {
	out := make([]*RailHub, len(hubs))
	for i, h := range hubs {
		out[i] = h.clone()
	}
	return out
}

// RailHubDatabase indexes freight rail hubs by ID, city UN/LOCODE, and spatial position.
type RailHubDatabase struct {
	hubs   []*RailHub
	byID   map[string]*RailHub
	byCode map[string][]*RailHub
	kdTree *KDTree[*RailHub]
}

// NewRailHubDatabase constructs a RailHubDatabase over hubs.
// Later duplicates with the same ID replace earlier entries in their original position.
func NewRailHubDatabase(hubs []*RailHub) (*RailHubDatabase, error) {
	byID := make(map[string]*RailHub, len(hubs))
	order := make([]string, 0, len(hubs))
	for i, h := range hubs {
		if h == nil {
			return nil, argErrorf("rail hub entry %d cannot be nil", i)
		}
		if strings.TrimSpace(h.ID) == "" {
			return nil, argErrorf("rail hub entry %d has blank ID", i)
		}
		key := strings.ToUpper(strings.TrimSpace(h.ID))
		if _, exists := byID[key]; !exists {
			order = append(order, key)
		}
		byID[key] = h.clone()
	}

	ordered := make([]*RailHub, len(order))
	byCode := make(map[string][]*RailHub)
	type posKey struct{ lon, lat float64 }
	seenPos := make(map[posKey]struct{}, len(order))
	treeItems := make([]KDItem[*RailHub], 0, len(order))

	for i, key := range order {
		h := byID[key]
		ordered[i] = h
		if strings.TrimSpace(h.Code) != "" {
			cKey := strings.ToUpper(strings.TrimSpace(h.Code))
			byCode[cKey] = append(byCode[cKey], h)
		}
		pk := posKey{lon: h.Coordinate.Longitude + 0.0, lat: h.Coordinate.Latitude + 0.0}
		if _, exists := seenPos[pk]; !exists {
			seenPos[pk] = struct{}{}
			treeItems = append(treeItems, KDItem[*RailHub]{Point: h.Coordinate, Value: h})
		}
	}

	tree, err := NewKDTree(treeItems)
	if err != nil {
		return nil, err
	}
	return &RailHubDatabase{
		hubs:   ordered,
		byID:   byID,
		byCode: byCode,
		kdTree: tree,
	}, nil
}

// Count returns the number of rail hubs.
func (db *RailHubDatabase) Count() int {
	return len(db.hubs)
}

// All returns copies of all rail hubs in first-seen order.
func (db *RailHubDatabase) All() []*RailHub {
	return cloneRailHubs(db.hubs)
}

// GetByID looks up a rail hub by its identifier case-insensitively.
func (db *RailHubDatabase) GetByID(id string) (*RailHub, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return nil, argErrorf("rail hub ID cannot be blank")
	}
	return db.byID[strings.ToUpper(trimmed)].clone(), nil
}

// GetByCode returns all rail hubs serving the given city UN/LOCODE case-insensitively.
func (db *RailHubDatabase) GetByCode(code string) ([]*RailHub, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, argErrorf("rail hub UN/LOCODE cannot be blank")
	}
	list := db.byCode[strings.ToUpper(trimmed)]
	if len(list) == 0 {
		return nil, nil
	}
	return cloneRailHubs(list), nil
}

// FindNearestRailHub returns the rail hub closest to coord, or nil when empty.
func (db *RailHubDatabase) FindNearestRailHub(coord Coordinate) (*RailHub, error) {
	item, ok, err := db.kdTree.Query(coord)
	if err != nil || !ok {
		return nil, err
	}
	return item.Value.clone(), nil
}
