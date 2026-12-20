package traderouter

import (
	"fmt"
	"strings"
)

func formatMovementText(movement *MovementResult, includeExplanations bool) string {
	var out strings.Builder

	kindWidth := 10
	for _, leg := range movement.Legs {
		if w := len(formatKindLabel(leg)) + 1; w > kindWidth {
			kindWidth = w
		}
	}
	blankLead := strings.Repeat(" ", 24+kindWidth)

	fmt.Fprintf(&out, "%-4s%-*s%-6s%-7s%-7s%9s %20s%24s%16s%16s%12s%20s  Choke points\n",
		"Leg", kindWidth, "Kind", "Mode", "From", "To", "Distance", "Distance basis",
		"Modelled transit time", "CO2e rate", "CO2e per tonne", "CO2e total", "Basis")
	fmt.Fprintf(&out, "%s%9s %20s%24s%16s%16s%12s\n",
		blankLead, "", "", "hours", "g per t-km", "kg per t cargo", "kg")

	for _, leg := range movement.Legs {
		props := leg.Feature.Properties
		basis := ""
		if props.DistanceBasis != nil {
			basis = *props.DistanceBasis
		}
		co2eBasis := ""
		if props.Co2eBasis != nil {
			co2eBasis = *props.Co2eBasis
		}
		var passages []string
		if props.TraversedPassages != nil {
			passages = *props.TraversedPassages
		}
		fmt.Fprintf(&out, "%-4d%-*s%-6s%-7s%-7s%9s %s%20s%24s%16s%16s%12s%20s  %s\n",
			leg.Sequence,
			kindWidth, formatKindLabel(leg),
			leg.Leg.Mode.String(),
			leg.From.Label(),
			leg.To.Label(),
			formatNumberCommas(leg.Length(), 0),
			movement.Units,
			basis,
			formatNumberCommas(leg.TransitHours(), 1),
			formatNumberCommas(leg.Co2eGramsPerTonneKm(), 1),
			formatNumberCommas(leg.Co2eKgPerTonne(), 1),
			formatNullableCommas(leg.Co2eKg()),
			co2eBasis,
			formatPassageNames(passages),
		)
	}

	fmt.Fprintf(&out, "%-*s%9s %s%20s%24s%16s%16s%12s%20s  %s\n",
		24+kindWidth, "Total",
		formatNumberCommas(movement.TotalLength, 0),
		movement.Units,
		"",
		formatNumberCommas(movement.TotalTransitHours, 1),
		"",
		formatNumberCommas(movement.TotalCo2eKgPerTonne, 1),
		formatNullableCommas(movement.TotalCo2eKg),
		"",
		formatCargoLabel(movement),
	)

	fmt.Fprintf(&out, "Modelled minimum = %s h travel + %s h sea operations + %s h port handling + %s h connections%s = %s h (%s days)\n",
		formatNumberCommas(movement.TotalDurationHours, 1),
		formatNumberCommas(movement.TotalOperationalAllowanceHours, 1),
		formatNumberCommas(movement.TotalPortHours, 0),
		formatNumberCommas(movement.TotalConnectionHours, 0),
		formatRailAllowancesSummary(movement),
		formatNumberCommas(movement.TotalTransitHours, 1),
		formatNumberCommas(movement.TotalTransitHours/24.0, 1),
	)

	if len(movement.CriticalPath) != len(movement.Legs) {
		parts := make([]string, len(movement.CriticalPath))
		for i, seq := range movement.CriticalPath {
			parts[i] = fmt.Sprintf("%d", seq)
		}
		fmt.Fprintf(&out, "%-14s = legs %s: the slowest pickup run, main carriage and the slowest delivery run\n",
			"Critical path", strings.Join(parts, ", "))
	}

	appendFallbackWarnings(&out, movement)

	if includeExplanations {
		out.WriteString(formatDistanceBasisExplanation(movement))
		out.WriteByte('\n')
		out.WriteString("Timing         = planning lower bound from configured assumptions; excludes carrier schedules, customs and disruption\n")
		out.WriteString("CO2e rate      = grams of CO2e emitted moving 1 tonne 1 km (configured factor for the mode)\n")
		out.WriteString("CO2e per tonne = rate × leg distance: kg of CO2e for each tonne of cargo carried over the leg\n")
		out.WriteString(formatTotalExplanation(movement))
		out.WriteByte('\n')
	}

	return strings.TrimRight(out.String(), "\r\n \t")
}

func appendFallbackWarnings(out *strings.Builder, movement *MovementResult) {
	for _, leg := range movement.Legs {
		props := leg.Feature.Properties
		if props.distanceFallback && props.DistanceWarning != nil && strings.TrimSpace(*props.DistanceWarning) != "" {
			fmt.Fprintf(out, "%-14s = %s\n", fmt.Sprintf("Leg %d warning", leg.Sequence), toSingleLine(*props.DistanceWarning))
		}
		if props.LocationWarning != nil && strings.TrimSpace(*props.LocationWarning) != "" {
			fmt.Fprintf(out, "%-14s = %s\n", fmt.Sprintf("Leg %d location", leg.Sequence), toSingleLine(*props.LocationWarning))
		}
	}
}

func toSingleLine(text string) string {
	// Replace all Unicode line endings recognized by .NET ReplaceLineEndings:
	// CRLF, CR, LF, NEL (U+0085), LS (U+2028), PS (U+2029), FF (U+000C).
	var b strings.Builder
	b.Grow(len(text))
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\r' {
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			b.WriteByte(' ')
		} else if r == '\n' || r == '\f' || r == '\u0085' || r == '\u2028' || r == '\u2029' {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimRight(b.String(), " \t\r\n\v\f\u0085\u2028\u2029")
}

func formatKindLabel(leg *LegResult) string {
	if leg.Run() == nil {
		return leg.Leg.Kind.String()
	}
	return fmt.Sprintf("%s[%s]", leg.Leg.Kind.String(), *leg.Run())
}

func formatPassageNames(passages []string) string {
	if len(passages) == 0 {
		return ""
	}
	names := make([]string, len(passages))
	for i, p := range passages {
		if n, err := PassageDisplayName(p); err == nil {
			names[i] = n
		} else {
			names[i] = p
		}
	}
	return strings.Join(names, ", ")
}

func formatDistanceBasisExplanation(movement *MovementResult) string {
	const network = "Distance basis = maritime_network/road_network are network routes"
	const calculated = "; circuity_estimate is a planning estimate; great_circle is straight-line"
	for _, leg := range movement.Legs {
		if leg.Feature.Properties.DistanceBasis != nil && *leg.Feature.Properties.DistanceBasis == "supplied" {
			return network + "; supplied is an externally provided route result" + calculated
		}
	}
	return network + calculated
}

func formatCargoLabel(movement *MovementResult) string {
	var parts []string
	if movement.CargoTonnes != nil {
		parts = append(parts, fmt.Sprintf("for %s t of cargo", formatNumberCommas(*movement.CargoTonnes, 0)))
	}
	if movement.CargoTeu != nil {
		prep := "for"
		if len(parts) > 0 {
			prep = "in"
		}
		parts = append(parts, fmt.Sprintf("%s %s TEU", prep, formatNumberCommas(*movement.CargoTeu, 0)))
	}
	return strings.Join(parts, " ")
}

func formatRailAllowancesSummary(movement *MovementResult) string {
	if movement.TotalRailTerminalHours+movement.TotalRailInterchangeHours+movement.TotalBorderHours <= 0.0 {
		return ""
	}
	return fmt.Sprintf(" + %s h rail terminals + %s h rail interchanges + %s h border crossings",
		formatNumberCommas(movement.TotalRailTerminalHours, 0),
		formatNumberCommas(movement.TotalRailInterchangeHours, 0),
		formatNumberCommas(movement.TotalBorderHours, 0),
	)
}

func formatNullableCommas(v *float64) string {
	if v == nil {
		return ""
	}
	return formatNumberCommas(*v, 0)
}

func formatTotalExplanation(movement *MovementResult) string {
	if movement.TotalCo2eKg == nil {
		return "CO2e total     = not calculated because cargo weight or TEU count was not supplied"
	}
	runLoads := false
	for _, leg := range movement.Legs {
		if leg.Feature.Properties.CargoKg != nil || leg.Feature.Properties.CargoTeu != nil {
			runLoads = true
			break
		}
	}
	const runLoadNote = "; pickup and delivery runs are charged on the load each leg carries"

	if movement.CargoTeu == nil {
		if runLoads {
			return "CO2e total     = kg of CO2e for this shipment: CO2e per tonne × the load each leg carries"
		}
		return "CO2e total     = kg of CO2e for this shipment: CO2e per tonne × cargo weight"
	}

	rate := "the configured"
	for _, leg := range movement.Legs {
		if leg.Leg.Mode == ModeSea && leg.Feature.Properties.Co2eGramsPerTeuKm != nil {
			rate = formatOptionalDecimalCommas(*leg.Feature.Properties.Co2eGramsPerTeuKm)
			break
		}
	}
	note := ""
	if runLoads {
		note = runLoadNote
	}
	return fmt.Sprintf("CO2e total     = kg of CO2e for this shipment: %s g per TEU-km on sea legs, the greater of cargo weight and 10 t per TEU on road and rail legs, cargo weight on air legs%s",
		rate, note)
}
