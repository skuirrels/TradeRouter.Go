package traderouter

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

//go:embed internal/data/*.gz internal/data/*.json
var embeddedData embed.FS

func readEmbeddedBytes(name string) ([]byte, error) {
	return embeddedData.ReadFile("internal/data/" + name)
}

func readEmbeddedGzip(name string) ([]byte, error) {
	raw, err := readEmbeddedBytes(name)
	if err != nil {
		return nil, dataErrorf("embedded resource '%s' not found: %v", name, err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, dataErrorf("failed to decompress '%s': %v", name, err)
	}
	defer zr.Close()
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, dataErrorf("failed to read decompressed '%s': %v", name, err)
	}
	return data, nil
}

// LoadMaritimeGraph loads and indexes the embedded marnet.json.gz maritime navigation graph.
func LoadMaritimeGraph() (*MaritimeGraph, error) {
	data, err := readEmbeddedGzip("marnet.json.gz")
	if err != nil {
		return nil, err
	}

	graph := newMaritimeGraphSized(10_000)
	s := jsonScan{b: data}
	if err := s.expect('{'); err != nil {
		return nil, dataErrorf("marnet.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == '}' {
			break
		}
		key, err := s.readString()
		if err != nil {
			return nil, dataErrorf("marnet.json.gz: %v", err)
		}
		if err := s.expect(':'); err != nil {
			return nil, dataErrorf("marnet.json.gz: %v", err)
		}
		switch key {
		case "nodes":
			if err := s.expect('['); err != nil {
				return nil, dataErrorf("marnet.json.gz nodes: %v", err)
			}
			for {
				s.skipWS()
				if s.peek() == ']' {
					s.i++
					break
				}
				if err := s.expect('['); err != nil {
					return nil, dataErrorf("marnet.json.gz node: %v", err)
				}
				lon, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz node lon: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("marnet.json.gz node: %v", err)
				}
				lat, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz node lat: %v", err)
				}
				if err := s.expect(']'); err != nil {
					return nil, dataErrorf("marnet.json.gz node: %v", err)
				}
				if _, err := graph.AddNode(Coordinate{Longitude: lon, Latitude: lat}); err != nil {
					return nil, err
				}
				s.skipComma()
			}
		case "edges":
			if err := s.expect('['); err != nil {
				return nil, dataErrorf("marnet.json.gz edges: %v", err)
			}
			for {
				s.skipWS()
				if s.peek() == ']' {
					s.i++
					break
				}
				if err := s.expect('['); err != nil {
					return nil, dataErrorf("marnet.json.gz edge: %v", err)
				}
				u, err := s.readInt()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz edge u: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("marnet.json.gz edge: %v", err)
				}
				v, err := s.readInt()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz edge v: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("marnet.json.gz edge: %v", err)
				}
				w, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz edge weight: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("marnet.json.gz edge: %v", err)
				}
				passage, err := s.readNullableString()
				if err != nil {
					return nil, dataErrorf("marnet.json.gz edge passage: %v", err)
				}
				if err := s.expect(']'); err != nil {
					return nil, dataErrorf("marnet.json.gz edge: %v", err)
				}
				if err := graph.AddDirectedEdge(u, v, w, passage); err != nil {
					return nil, err
				}
				s.skipComma()
			}
		default:
			if err := s.skipValue(); err != nil {
				return nil, dataErrorf("marnet.json.gz skip %s: %v", key, err)
			}
		}
		s.skipComma()
	}

	if err := graph.BuildIndex(); err != nil {
		return nil, err
	}
	return graph, nil
}

// LoadRailGraph loads and indexes the embedded rail-narn.json.gz North American rail network.
func LoadRailGraph() (*MaritimeGraph, error) {
	data, err := readEmbeddedGzip("rail-narn.json.gz")
	if err != nil {
		return nil, err
	}

	graph := newMaritimeGraphSized(90_000)
	var owners []string
	type rawEdge struct {
		u, v     int
		w        float64
		ownerIdx int
	}
	edges := make([]rawEdge, 0, 92_000)

	s := jsonScan{b: data}
	if err := s.expect('{'); err != nil {
		return nil, dataErrorf("rail-narn.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == '}' {
			break
		}
		key, err := s.readString()
		if err != nil {
			return nil, dataErrorf("rail-narn.json.gz: %v", err)
		}
		if err := s.expect(':'); err != nil {
			return nil, dataErrorf("rail-narn.json.gz: %v", err)
		}
		switch key {
		case "owners":
			if err := s.expect('['); err != nil {
				return nil, dataErrorf("rail-narn.json.gz owners: %v", err)
			}
			for {
				s.skipWS()
				if s.peek() == ']' {
					s.i++
					break
				}
				o, err := s.readNullableString()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz owner: %v", err)
				}
				owners = append(owners, o)
				s.skipComma()
			}
		case "nodes":
			if err := s.expect('['); err != nil {
				return nil, dataErrorf("rail-narn.json.gz nodes: %v", err)
			}
			for {
				s.skipWS()
				if s.peek() == ']' {
					s.i++
					break
				}
				if err := s.expect('['); err != nil {
					return nil, dataErrorf("rail-narn.json.gz node: %v", err)
				}
				lon, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz node lon: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("rail-narn.json.gz node: %v", err)
				}
				lat, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz node lat: %v", err)
				}
				if err := s.expect(']'); err != nil {
					return nil, dataErrorf("rail-narn.json.gz node: %v", err)
				}
				if _, err := graph.AddNode(Coordinate{Longitude: lon, Latitude: lat}); err != nil {
					return nil, err
				}
				s.skipComma()
			}
		case "edges":
			if err := s.expect('['); err != nil {
				return nil, dataErrorf("rail-narn.json.gz edges: %v", err)
			}
			for {
				s.skipWS()
				if s.peek() == ']' {
					s.i++
					break
				}
				if err := s.expect('['); err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge: %v", err)
				}
				u, err := s.readInt()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge u: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge: %v", err)
				}
				v, err := s.readInt()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge v: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge: %v", err)
				}
				w, err := s.readFloat64()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge weight: %v", err)
				}
				if err := s.expect(','); err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge: %v", err)
				}
				ownerIdx, err := s.readInt()
				if err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge owner: %v", err)
				}
				if err := s.expect(']'); err != nil {
					return nil, dataErrorf("rail-narn.json.gz edge: %v", err)
				}
				edges = append(edges, rawEdge{u: u, v: v, w: w, ownerIdx: ownerIdx})
				s.skipComma()
			}
		default:
			if err := s.skipValue(); err != nil {
				return nil, dataErrorf("rail-narn.json.gz skip %s: %v", key, err)
			}
		}
		s.skipComma()
	}

	for _, e := range edges {
		var owner string
		if e.ownerIdx >= 0 && e.ownerIdx < len(owners) {
			owner = owners[e.ownerIdx]
		}
		if err := graph.AddDirectedEdge(e.u, e.v, e.w, owner); err != nil {
			return nil, err
		}
		if err := graph.AddDirectedEdge(e.v, e.u, e.w, owner); err != nil {
			return nil, err
		}
	}

	if err := graph.BuildIndex(); err != nil {
		return nil, err
	}
	return graph, nil
}

// LoadPortDatabase loads and indexes the embedded ports.json.gz dataset.
func LoadPortDatabase() (*PortDatabase, error) {
	data, err := readEmbeddedGzip("ports.json.gz")
	if err != nil {
		return nil, err
	}
	var rawPorts []struct {
		Port        string   `json:"port"`
		Name        string   `json:"name"`
		Country     string   `json:"cty"`
		Terminal    float64  `json:"t"`
		X           float64  `json:"x"`
		Y           float64  `json:"y"`
		ToCountries []string `json:"to_cty"`
	}
	if err := json.Unmarshal(data, &rawPorts); err != nil {
		return nil, dataErrorf("ports.json.gz: %v", err)
	}
	ports := make([]*Port, len(rawPorts))
	for i, rp := range rawPorts {
		to := make([]string, 0, len(rp.ToCountries))
		for _, c := range rp.ToCountries {
			if c != "" {
				to = append(to, c)
			}
		}
		ports[i] = &Port{
			PortCode:     rp.Port,
			Name:         rp.Name,
			Country:      rp.Country,
			TerminalFlag: rp.Terminal,
			ToCountries:  to,
			Coordinate:   Coordinate{Longitude: rp.X, Latitude: rp.Y},
		}
	}
	return newPortDatabaseOwning(ports)
}

type supplementEntry struct {
	Code   string  `json:"code"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
	Source string  `json:"source"`
}

type functionSupplementEntry struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

func loadUnLocodeSupplement() (map[string]struct {
	coord  Coordinate
	source string
}, error) {
	data, err := readEmbeddedGzip("unlocode-supplement.json.gz")
	if err != nil {
		return nil, err
	}
	var items []supplementEntry
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, dataErrorf("unlocode-supplement.json.gz: %v", err)
	}
	result := make(map[string]struct {
		coord  Coordinate
		source string
	}, len(items))
	for _, it := range items {
		src := it.Source
		if src == "" {
			src = "supplement"
		}
		result[strings.ToUpper(it.Code)] = struct {
			coord  Coordinate
			source string
		}{
			coord:  Coordinate{Longitude: it.Lon, Latitude: it.Lat},
			source: src,
		}
	}
	return result, nil
}

func loadFunctionSupplementEntries(fileName string) ([]functionSupplementEntry, error) {
	data, err := readEmbeddedBytes(fileName)
	if err != nil {
		return nil, nil
	}
	var items []functionSupplementEntry
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, dataErrorf("%s: %v", fileName, err)
	}
	return items, nil
}

func loadFunctionSupplementSet(fileName string) (map[string]struct{}, error) {
	items, err := loadFunctionSupplementEntries(fileName)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(items))
	for _, it := range items {
		if it.Code != "" {
			out[strings.ToUpper(it.Code)] = struct{}{}
		}
	}
	return out, nil
}

func loadRawUnLocodeFunctions() (map[string]LocationFunctions, error) {
	data, err := readEmbeddedGzip("unlocode.json.gz")
	if err != nil {
		return nil, err
	}
	result := make(map[string]LocationFunctions, 120_000)
	s := jsonScan{b: data}
	if err := s.expect('['); err != nil {
		return nil, dataErrorf("unlocode.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == ']' {
			break
		}
		if err := s.expect('['); err != nil {
			return nil, dataErrorf("unlocode.json.gz row: %v", err)
		}
		code, err := s.readString()
		if err != nil {
			return nil, err
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		if _, err := s.readNullableString(); err != nil {
			return nil, err
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		if _, _, err := s.readNullableFloat64(); err != nil {
			return nil, err
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		if _, _, err := s.readNullableFloat64(); err != nil {
			return nil, err
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		fn, err := s.readInt()
		if err != nil {
			return nil, err
		}
		if err := s.expect(']'); err != nil {
			return nil, err
		}
		result[strings.ToUpper(code)] = LocationFunctions(fn)
		s.skipComma()
	}
	return result, nil
}

// LoadUnLocodes loads the embedded UN/LOCODE database merged with all coordinate and function supplements.
func LoadUnLocodes() (*UnLocodeDatabase, error) {
	data, err := readEmbeddedGzip("unlocode.json.gz")
	if err != nil {
		return nil, err
	}
	supplement, err := loadUnLocodeSupplement()
	if err != nil {
		return nil, err
	}
	seaSup, err := loadFunctionSupplementSet("unlocode-seaport-supplement.json")
	if err != nil {
		return nil, err
	}
	railSup, err := loadFunctionSupplementSet("unlocode-rail-supplement.json")
	if err != nil {
		return nil, err
	}
	airSup, err := loadFunctionSupplementSet("unlocode-airport-supplement.json")
	if err != nil {
		return nil, err
	}

	entries := make([]*UnLocode, 0, 118_000)
	s := jsonScan{b: data}
	if err := s.expect('['); err != nil {
		return nil, dataErrorf("unlocode.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == ']' {
			break
		}
		if err := s.expect('['); err != nil {
			return nil, dataErrorf("unlocode.json.gz row: %v", err)
		}
		code, err := s.readString()
		if err != nil {
			return nil, dataErrorf("unlocode.json.gz code: %v", err)
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		name, err := s.readNullableString()
		if err != nil {
			return nil, dataErrorf("unlocode.json.gz name: %v", err)
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		lon, hasLon, err := s.readNullableFloat64()
		if err != nil {
			return nil, dataErrorf("unlocode.json.gz lon: %v", err)
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		lat, hasLat, err := s.readNullableFloat64()
		if err != nil {
			return nil, dataErrorf("unlocode.json.gz lat: %v", err)
		}
		if err := s.expect(','); err != nil {
			return nil, err
		}
		fnInt, err := s.readInt()
		if err != nil {
			return nil, dataErrorf("unlocode.json.gz functions: %v", err)
		}
		if err := s.expect(']'); err != nil {
			return nil, err
		}

		upper := strings.ToUpper(code)
		functions := LocationFunctions(fnInt)
		if _, ok := seaSup[upper]; ok {
			functions |= FuncSeaPort
		}
		if _, ok := railSup[upper]; ok {
			functions |= FuncRailTerminal
		}
		if _, ok := airSup[upper]; ok {
			functions |= FuncAirport
		}

		var coord *Coordinate
		coordSource := ""
		if hasLon && hasLat {
			c := Coordinate{Longitude: lon, Latitude: lat}
			coord = &c
			coordSource = "UNECE"
		}
		if extra, ok := supplement[upper]; ok {
			c := extra.coord
			coord = &c
			coordSource = extra.source
		}

		entries = append(entries, &UnLocode{
			Code:             code,
			Name:             name,
			Coordinate:       coord,
			Functions:        functions,
			CoordinateSource: coordSource,
		})
		s.skipComma()
	}
	return newUnLocodeDatabaseOwning(entries), nil
}

// LoadSeaAreaCatalogue loads sea-areas.json containing the 43 Natural Earth marine area entries.
func LoadSeaAreaCatalogue() ([]SeaAreaInfo, error) {
	data, err := readEmbeddedBytes("sea-areas.json")
	if err != nil {
		return nil, dataErrorf("embedded resource 'sea-areas.json' not found: %v", err)
	}
	var raw []struct {
		ID       *string `json:"id"`
		Name     *string `json:"name"`
		Wikidata *string `json:"wikidata"`
		NeID     *int64  `json:"ne_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, dataErrorf("sea-areas.json: %v", err)
	}
	out := make([]SeaAreaInfo, len(raw))
	for i, r := range raw {
		if r.ID == nil {
			return nil, dataErrorf("a sea area has no id")
		}
		if r.Name == nil {
			return nil, dataErrorf("a sea area has no name")
		}
		if r.Wikidata == nil {
			return nil, dataErrorf("a sea area has no Wikidata item")
		}
		if r.NeID == nil {
			return nil, dataErrorf("a sea area has no ne_id")
		}
		out[i] = SeaAreaInfo{
			ID:       *r.ID,
			Name:     *r.Name,
			Wikidata: *r.Wikidata,
			NeID:     *r.NeID,
		}
	}
	return out, nil
}

func loadSeaAreaIndex() (*seaAreaIndex, error) {
	data, err := readEmbeddedGzip("sea-area-polygons.json.gz")
	if err != nil {
		return nil, err
	}
	catalogue, err := SeaAreaCatalogue()
	if err != nil {
		return nil, err
	}

	// Fast custom scan of sea-area-polygons.json.gz:
	// {"areas":[{"ne_id":..., "polygons":[[[[lon,lat],...],...],...]},...]}
	ringsByNeID := make(map[int64][][]float64, len(catalogue))
	s := jsonScan{b: data}
	if err := s.expect('{'); err != nil {
		return nil, dataErrorf("sea-area-polygons.json.gz: %v", err)
	}
	for {
		s.skipWS()
		if s.peek() == '}' {
			break
		}
		key, err := s.readString()
		if err != nil {
			return nil, dataErrorf("sea-area-polygons.json.gz: %v", err)
		}
		if err := s.expect(':'); err != nil {
			return nil, dataErrorf("sea-area-polygons.json.gz: %v", err)
		}
		if key != "areas" {
			if err := s.skipValue(); err != nil {
				return nil, dataErrorf("sea-area-polygons.json.gz: %v", err)
			}
			s.skipComma()
			continue
		}
		if err := s.expect('['); err != nil {
			return nil, dataErrorf("sea-area-polygons.json.gz areas: %v", err)
		}
		for {
			s.skipWS()
			if s.peek() == ']' {
				s.i++
				break
			}
			if err := s.expect('{'); err != nil {
				return nil, dataErrorf("sea-area-polygons.json.gz area: %v", err)
			}
			var neID int64
			var rings [][]float64
			for {
				s.skipWS()
				if s.peek() == '}' {
					s.i++
					break
				}
				akey, err := s.readString()
				if err != nil {
					return nil, err
				}
				if err := s.expect(':'); err != nil {
					return nil, err
				}
				switch akey {
				case "ne_id":
					v, err := s.readInt64()
					if err != nil {
						return nil, err
					}
					neID = v
				case "polygons":
					if err := s.expect('['); err != nil {
						return nil, err
					}
					for {
						s.skipWS()
						if s.peek() == ']' {
							s.i++
							break
						}
						if err := s.expect('['); err != nil {
							return nil, err
						}
						for {
							s.skipWS()
							if s.peek() == ']' {
								s.i++
								break
							}
							if err := s.expect('['); err != nil {
								return nil, err
							}
							flat := make([]float64, 0, 64)
							for {
								s.skipWS()
								if s.peek() == ']' {
									s.i++
									break
								}
								if err := s.expect('['); err != nil {
									return nil, err
								}
								lon, err := s.readFloat64()
								if err != nil {
									return nil, err
								}
								if err := s.expect(','); err != nil {
									return nil, err
								}
								lat, err := s.readFloat64()
								if err != nil {
									return nil, err
								}
								if err := s.expect(']'); err != nil {
									return nil, err
								}
								flat = append(flat, lon, lat)
								s.skipComma()
							}
							rings = append(rings, flat)
							s.skipComma()
						}
						s.skipComma()
					}
				default:
					if err := s.skipValue(); err != nil {
						return nil, err
					}
				}
				s.skipComma()
			}
			ringsByNeID[neID] = rings
			s.skipComma()
		}
		s.skipComma()
	}

	inputs := make([]seaAreaInput, len(catalogue))
	for i, info := range catalogue {
		rings, ok := ringsByNeID[info.NeID]
		if !ok {
			return nil, dataErrorf("No polygon for sea area '%s' (ne_id %d).", info.ID, info.NeID)
		}
		inputs[i] = seaAreaInput{info: info, rings: rings}
	}
	return newSeaAreaIndex(inputs)
}

// LoadPortCodeAliases loads port-code-aliases.json mapping official UN/LOCODEs to port-list codes.
// Keys are upper-cased for case-insensitive lookup.
func LoadPortCodeAliases() (map[string]string, error) {
	data, err := readEmbeddedBytes("port-code-aliases.json")
	if err != nil {
		return map[string]string{}, nil
	}
	var raw []struct {
		Code string `json:"code"`
		Port string `json:"port"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, dataErrorf("port-code-aliases.json: %v", err)
	}
	out := make(map[string]string, len(raw))
	for _, item := range raw {
		if item.Code != "" && item.Port != "" {
			out[strings.ToUpper(item.Code)] = item.Port
		}
	}
	return out, nil
}

// LoadRailHubs loads rail-hubs.json containing US intermodal TOFC/COFC rail terminals.
func LoadRailHubs() (*RailHubDatabase, error) {
	data, err := readEmbeddedBytes("rail-hubs.json")
	if err != nil {
		return nil, dataErrorf("embedded resource 'rail-hubs.json' not found: %v", err)
	}
	var raw []struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		Country   string  `json:"country"`
		Code      string  `json:"code"`
		City      string  `json:"city"`
		State     string  `json:"state"`
		Railroads string  `json:"railroads"`
		Lon       float64 `json:"lon"`
		Lat       float64 `json:"lat"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, dataErrorf("rail-hubs.json: %v", err)
	}
	hubs := make([]*RailHub, len(raw))
	for i, r := range raw {
		hubs[i] = &RailHub{
			ID:         r.ID,
			Name:       r.Name,
			Country:    r.Country,
			Code:       r.Code,
			City:       r.City,
			State:      r.State,
			Railroads:  r.Railroads,
			Coordinate: Coordinate{Longitude: r.Lon, Latitude: r.Lat},
		}
	}
	return NewRailHubDatabase(hubs)
}

// jsonScan is a minimal, zero-reflection JSON scanner for the large embedded tuple datasets.
type jsonScan struct {
	b []byte
	i int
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

func (s *jsonScan) expect(ch byte) error {
	s.skipWS()
	if s.i >= len(s.b) || s.b[s.i] != ch {
		return dataErrorf("expected '%c' at byte %d", ch, s.i)
	}
	s.i++
	return nil
}

func (s *jsonScan) skipComma() {
	s.skipWS()
	if s.i < len(s.b) && s.b[s.i] == ',' {
		s.i++
	}
}

func (s *jsonScan) readString() (string, error) {
	s.skipWS()
	if s.i >= len(s.b) || s.b[s.i] != '"' {
		return "", dataErrorf("expected string at byte %d", s.i)
	}
	start := s.i
	s.i++
	escaped := false
	for s.i < len(s.b) {
		c := s.b[s.i]
		s.i++
		if c == '\\' {
			escaped = true
			if s.i < len(s.b) {
				s.i++
			}
			continue
		}
		if c == '"' {
			if !escaped {
				return string(s.b[start+1 : s.i-1]), nil
			}
			var out string
			if err := json.Unmarshal(s.b[start:s.i], &out); err != nil {
				return "", err
			}
			return out, nil
		}
	}
	return "", dataErrorf("unterminated string at byte %d", start)
}

func (s *jsonScan) readNullableString() (string, error) {
	s.skipWS()
	if s.peek() == 'n' {
		if s.i+4 <= len(s.b) && string(s.b[s.i:s.i+4]) == "null" {
			s.i += 4
			return "", nil
		}
		return "", dataErrorf("invalid null literal at byte %d", s.i)
	}
	return s.readString()
}

func (s *jsonScan) readNumberToken() ([]byte, error) {
	s.skipWS()
	start := s.i
	for s.i < len(s.b) {
		c := s.b[s.i]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			s.i++
			continue
		}
		break
	}
	if s.i == start {
		return nil, dataErrorf("expected number at byte %d", start)
	}
	return s.b[start:s.i], nil
}

func (s *jsonScan) readInt() (int, error) {
	tok, err := s.readNumberToken()
	if err != nil {
		return 0, err
	}
	v, err := strconv.Atoi(string(tok))
	if err != nil {
		return 0, err
	}
	return v, nil
}

func (s *jsonScan) readInt64() (int64, error) {
	tok, err := s.readNumberToken()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(string(tok), 10, 64)
}

func (s *jsonScan) readFloat64() (float64, error) {
	tok, err := s.readNumberToken()
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(string(tok), 64)
}

func (s *jsonScan) readNullableFloat64() (float64, bool, error) {
	s.skipWS()
	if s.peek() == 'n' {
		if s.i+4 <= len(s.b) && string(s.b[s.i:s.i+4]) == "null" {
			s.i += 4
			return 0, false, nil
		}
		return 0, false, dataErrorf("invalid null literal at byte %d", s.i)
	}
	v, err := s.readFloat64()
	if err != nil {
		return 0, false, err
	}
	return v, true, nil
}

func (s *jsonScan) skipValue() error {
	s.skipWS()
	switch s.peek() {
	case '"':
		_, err := s.readString()
		return err
	case '{':
		s.i++
		for {
			s.skipWS()
			if s.peek() == '}' {
				s.i++
				return nil
			}
			if _, err := s.readString(); err != nil {
				return err
			}
			if err := s.expect(':'); err != nil {
				return err
			}
			if err := s.skipValue(); err != nil {
				return err
			}
			s.skipComma()
		}
	case '[':
		s.i++
		for {
			s.skipWS()
			if s.peek() == ']' {
				s.i++
				return nil
			}
			if err := s.skipValue(); err != nil {
				return err
			}
			s.skipComma()
		}
	case 't':
		if s.i+4 <= len(s.b) && string(s.b[s.i:s.i+4]) == "true" {
			s.i += 4
			return nil
		}
		return dataErrorf("invalid token at byte %d", s.i)
	case 'f':
		if s.i+5 <= len(s.b) && string(s.b[s.i:s.i+5]) == "false" {
			s.i += 5
			return nil
		}
		return dataErrorf("invalid token at byte %d", s.i)
	case 'n':
		if s.i+4 <= len(s.b) && string(s.b[s.i:s.i+4]) == "null" {
			s.i += 4
			return nil
		}
		return dataErrorf("invalid token at byte %d", s.i)
	default:
		_, err := s.readNumberToken()
		return err
	}
}
