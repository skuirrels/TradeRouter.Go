package traderouter

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var legLineRegex = regexp.MustCompile(
	`(?i)^\s*(?:([a-z]+)(?:\[([^\[\]]+)\])?\s+)??(?:from\s+)?(?:(port|place|airport|station|terminal|depot)\s+)?([A-Z]{2}[A-Z0-9]{3})\s+to\s+(?:(port|place|airport|station|terminal|depot)\s+)?([A-Z]{2}[A-Z0-9]{3})\s+([a-z]+)(?:\s+((?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)\s*kg)?(?:\s+((?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)\s*teu)?(?:\s+((?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)\s*kg)?\s*\.?\s*$`,
)

const expectedLegForm = "[Pickup|Delivery][[run]] [port|place|airport|station|terminal|depot] CODE to [port|place|airport|...] CODE Sea|Road|Rail|Air [N kg] [N TEU], weight and TEU in either order"

// ParseMovement parses one movement leg per non-blank line.
// Errors name the 1-based line number in the input text.
func ParseMovement(legsText string) ([]*MovementLeg, error) {
	lines := strings.Split(legsText, "\n")
	var legs []*MovementLeg
	for i, raw := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		leg, err := parseMovementLine(line, i+1)
		if err != nil {
			return nil, err
		}
		legs = append(legs, leg)
	}
	if len(legs) == 0 {
		return nil, formatErrorf("No legs found.")
	}
	return legs, nil
}

// TryParseMovementLine parses a single leg line, returning nil if it is blank or invalid.
func TryParseMovementLine(line string) *MovementLeg {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}
	leg, err := parseMovementLine(trimmed, 1)
	if err != nil {
		return nil
	}
	return leg
}

func parseMovementLine(line string, lineNumber int) (*MovementLeg, error) {
	m := legLineRegex.FindStringSubmatch(collapseWhitespace(line))
	if m == nil {
		return nil, formatErrorf(`Line %d is not a recognised leg: "%s". Expected "%s".`, lineNumber, line, expectedLegForm)
	}

	kindText := m[1]
	runText := m[2]
	fromKindText := m[3]
	fromCode := m[4]
	toKindText := m[5]
	toCode := m[6]
	modeText := m[7]
	kg1 := m[8]
	teuText := m[9]
	kg2 := m[10]

	kind := LegMain
	if kindText != "" {
		parsed, ok := TryParseKind(kindText)
		if !ok {
			return nil, formatErrorf(`Line %d: unknown leg kind "%s". Expected Pickup, Delivery or Main.`, lineNumber, kindText)
		}
		kind = parsed
	}
	if kg1 != "" && kg2 != "" {
		return nil, formatErrorf(`Line %d gives a stop weight twice: "%s".`, lineNumber, line)
	}
	mode, ok := TryParseMode(modeText)
	if !ok {
		return nil, formatErrorf(`Line %d: unknown transport mode "%s". Expected Sea, Road, Rail or Air.`, lineNumber, modeText)
	}

	kgText := kg1
	if kgText == "" {
		kgText = kg2
	}
	stopKg, err := parseStopAmount(kgText, lineNumber, "kg")
	if err != nil {
		return nil, err
	}
	stopTeu, err := parseStopAmount(teuText, lineNumber, "TEU")
	if err != nil {
		return nil, err
	}

	fromLoc, err := LocationFromCode(fromCode)
	if err != nil {
		return nil, err
	}
	toLoc, err := LocationFromCode(toCode)
	if err != nil {
		return nil, err
	}

	var runPtr *string
	if runText != "" {
		r := strings.TrimSpace(runText)
		runPtr = &r
	}
	return &MovementLeg{
		From:     fromLoc,
		To:       toLoc,
		Mode:     mode,
		Kind:     kind,
		FromKind: parseWaypointKind(fromKindText),
		ToKind:   parseWaypointKind(toKindText),
		Run:      runPtr,
		StopKg:   stopKg,
		StopTeu:  stopTeu,
	}, nil
}

func collapseWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inWS := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inWS {
				b.WriteByte(' ')
			}
			inWS = true
		} else {
			b.WriteRune(r)
			inWS = false
		}
	}
	return b.String()
}

func parseStopAmount(text string, lineNumber int, unit string) (*float64, error) {
	if text == "" {
		return nil, nil
	}
	clean := strings.ReplaceAll(text, ",", "")
	val, err := strconv.ParseFloat(clean, 64)
	if err != nil || val <= 0 {
		return nil, formatErrorf(`Line %d: "%s %s" is not a positive amount.`, lineNumber, text, unit)
	}
	return &val, nil
}

func parseWaypointKind(text string) WaypointKind {
	switch strings.ToLower(text) {
	case "":
		return WaypointUnspecified
	case "place":
		return WaypointPlace
	case "port":
		return WaypointPort
	case "airport":
		return WaypointAirport
	case "station":
		return WaypointStation
	case "terminal":
		return WaypointTerminal
	case "depot":
		return WaypointDepot
	default:
		return WaypointUnspecified
	}
}
