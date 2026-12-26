package traderouter

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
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
		return nil, dataErrorf("embedded resource '%s' not found: %w", name, err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, dataErrorf("failed to decompress '%s': %w", name, err)
	}
	defer zr.Close()
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, dataErrorf("failed to read decompressed '%s': %w", name, err)
	}
	return data, nil
}

// LoadMaritimeGraph loads and indexes the embedded marnet.json.gz maritime navigation graph.
func LoadMaritimeGraph() (*MaritimeGraph, error) {
	const name = "marnet.json.gz"
	data, err := readEmbeddedGzip(name)
	if err != nil {
		return nil, err
	}
	return parseMaritimeGraph(name, data)
}

// parseMaritimeGraph reads {"nodes":[[lon,lat],...],"edges":[[from,to,weight,passage],...]}.
func parseMaritimeGraph(name string, data []byte) (*MaritimeGraph, error) {
	graph := newMaritimeGraphSized(10_000)
	s := jsonScan{b: data}
	s.object(func(key string) {
		switch key {
		case "nodes":
			s.array(func() { s.node(graph) })
		case "edges":
			s.array(func() {
				s.expect('[')
				u := s.readInt()
				s.expect(',')
				v := s.readInt()
				s.expect(',')
				w := s.readFloat64()
				s.expect(',')
				passage := s.readNullableString()
				s.expect(']')
				if s.err == nil {
					s.fail(graph.AddDirectedEdge(u, v, w, passage))
				}
			})
		default:
			s.skipValue()
		}
	})
	return finishGraph(name, graph, s.err)
}

// LoadRailGraph loads and indexes the embedded rail-narn.json.gz North American rail network.
func LoadRailGraph() (*MaritimeGraph, error) {
	const name = "rail-narn.json.gz"
	data, err := readEmbeddedGzip(name)
	if err != nil {
		return nil, err
	}
	return parseRailGraph(name, data)
}

// parseRailGraph reads {"owners":[name,...],"nodes":[[lon,lat],...],"edges":[[from,to,weight,owner],...]}.
// Each edge is usable in both directions.
func parseRailGraph(name string, data []byte) (*MaritimeGraph, error) {
	type rawEdge struct {
		u, v     int
		w        float64
		ownerIdx int
	}
	graph := newMaritimeGraphSized(90_000)
	var owners []string
	edges := make([]rawEdge, 0, 92_000) // held back because "owners" may come after "edges"
	s := jsonScan{b: data}
	s.object(func(key string) {
		switch key {
		case "owners":
			s.array(func() { owners = append(owners, s.readNullableString()) })
		case "nodes":
			s.array(func() { s.node(graph) })
		case "edges":
			s.array(func() {
				var e rawEdge
				s.expect('[')
				e.u = s.readInt()
				s.expect(',')
				e.v = s.readInt()
				s.expect(',')
				e.w = s.readFloat64()
				s.expect(',')
				e.ownerIdx = s.readInt()
				s.expect(']')
				edges = append(edges, e)
			})
		default:
			s.skipValue()
		}
	})
	for _, e := range edges {
		if s.err != nil {
			break
		}
		var owner string
		if e.ownerIdx >= 0 && e.ownerIdx < len(owners) {
			owner = owners[e.ownerIdx]
		}
		s.fail(graph.AddDirectedEdge(e.u, e.v, e.w, owner))
		s.fail(graph.AddDirectedEdge(e.v, e.u, e.w, owner))
	}
	return finishGraph(name, graph, s.err)
}

// finishGraph indexes a parsed graph. A dataset without nodes or edges is an error, because it
// would otherwise load as a network on which nothing can be routed.
func finishGraph(name string, graph *MaritimeGraph, err error) (*MaritimeGraph, error) {
	if err != nil {
		return nil, dataErrorf("%s: %w", name, err)
	}
	if nodes, edges := graph.NodeCount(), graph.EdgeCount(); nodes == 0 || edges == 0 {
		return nil, dataErrorf("%s has %d nodes and %d edges; both are required", name, nodes, edges)
	}
	if err := graph.BuildIndex(); err != nil {
		return nil, dataErrorf("%s: %w", name, err)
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
		return nil, dataErrorf("ports.json.gz: %w", err)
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
		return nil, dataErrorf("unlocode-supplement.json.gz: %w", err)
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
		return nil, dataErrorf("embedded resource '%s' not found: %w", fileName, err)
	}
	var items []functionSupplementEntry
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, dataErrorf("%s: %w", fileName, err)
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

type rawUnLocode struct {
	code, name string
	coordinate *Coordinate
	functions  LocationFunctions
}

// scanUnLocodes reads the published rows [code,name,lon,lat,functions] and passes each to visit.
func scanUnLocodes(visit func(rawUnLocode)) error {
	const name = "unlocode.json.gz"
	data, err := readEmbeddedGzip(name)
	if err != nil {
		return err
	}
	s := jsonScan{b: data}
	s.array(func() {
		var row rawUnLocode
		s.expect('[')
		row.code = s.readString()
		s.expect(',')
		row.name = s.readNullableString()
		s.expect(',')
		lon, hasLon := s.readNullableFloat64()
		s.expect(',')
		lat, hasLat := s.readNullableFloat64()
		s.expect(',')
		row.functions = LocationFunctions(s.readInt())
		s.expect(']')
		if hasLon != hasLat {
			s.fail(dataErrorf("%s has only half a coordinate", row.code))
		}
		if hasLon && hasLat {
			row.coordinate = &Coordinate{Longitude: lon, Latitude: lat}
		}
		if s.err == nil {
			visit(row)
		}
	})
	if s.err != nil {
		return dataErrorf("%s: %w", name, s.err)
	}
	return nil
}

// LoadUnLocodes loads the embedded UN/LOCODE database merged with all coordinate and function supplements.
func LoadUnLocodes() (*UnLocodeDatabase, error) {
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
	err = scanUnLocodes(func(row rawUnLocode) {
		upper := strings.ToUpper(row.code)
		functions := row.functions
		if _, ok := seaSup[upper]; ok {
			functions |= FuncSeaPort
		}
		if _, ok := railSup[upper]; ok {
			functions |= FuncRailTerminal
		}
		if _, ok := airSup[upper]; ok {
			functions |= FuncAirport
		}

		coord := row.coordinate
		coordSource := ""
		if coord != nil {
			coordSource = "UNECE"
		}
		if extra, ok := supplement[upper]; ok {
			c := extra.coord
			coord = &c
			coordSource = extra.source
		}

		entries = append(entries, &UnLocode{
			Code:             row.code,
			Name:             row.name,
			Coordinate:       coord,
			Functions:        functions,
			CoordinateSource: coordSource,
		})
	})
	if err != nil {
		return nil, err
	}
	return newUnLocodeDatabaseOwning(entries), nil
}

// LoadSeaAreaCatalogue loads sea-areas.json containing the 43 Natural Earth marine area entries.
func LoadSeaAreaCatalogue() ([]SeaAreaInfo, error) {
	data, err := readEmbeddedBytes("sea-areas.json")
	if err != nil {
		return nil, dataErrorf("embedded resource 'sea-areas.json' not found: %w", err)
	}
	var raw []struct {
		ID       *string `json:"id"`
		Name     *string `json:"name"`
		Wikidata *string `json:"wikidata"`
		NeID     *int64  `json:"ne_id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, dataErrorf("sea-areas.json: %w", err)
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

	// {"areas":[{"ne_id":..., "polygons":[[[[lon,lat],...],...],...]},...]}
	ringsByNeID := make(map[int64][][]float64, len(catalogue))
	s := jsonScan{b: data}
	s.object(func(key string) {
		if key != "areas" {
			s.skipValue()
			return
		}
		s.array(func() {
			var neID int64
			var rings [][]float64
			s.object(func(key string) {
				switch key {
				case "ne_id":
					neID = s.readInt64()
				case "polygons":
					s.array(func() {
						s.array(func() {
							ring := make([]float64, 0, 64)
							s.array(func() {
								lon, lat := s.readLonLat()
								ring = append(ring, lon, lat)
							})
							rings = append(rings, ring)
						})
					})
				default:
					s.skipValue()
				}
			})
			ringsByNeID[neID] = rings
		})
	})
	if s.err != nil {
		return nil, dataErrorf("sea-area-polygons.json.gz: %w", s.err)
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
		return nil, dataErrorf("embedded resource 'port-code-aliases.json' not found: %w", err)
	}
	var raw []struct {
		Code string `json:"code"`
		Port string `json:"port"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, dataErrorf("port-code-aliases.json: %w", err)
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
		return nil, dataErrorf("embedded resource 'rail-hubs.json' not found: %w", err)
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
		return nil, dataErrorf("rail-hubs.json: %w", err)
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
