package traderouter

import (
	"math"
	"strconv"
	"strings"
)

// roundAwayFromZero rounds v to decimals places using half-away-from-zero semantics,
// matching .NET's Math.Round(..., MidpointRounding.AwayFromZero) and folding -0.0 to +0.0.
func roundAwayFromZero(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	if decimals <= 0 {
		return math.Round(v) + 0.0
	}
	scale := math.Pow10(decimals)
	return math.Round(v*scale)/scale + 0.0
}

// formatNumberCommas formats v with fixed decimals using invariant ASCII digits and ','
// thousands grouping, matching .NET :N0 and :N1. Like .NET, it rounds the exact binary value and
// sends exact ties to the even digit, so 12.5 becomes "12".
func formatNumberCommas(v float64, decimals int) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	return insertCommas(strconv.FormatFloat(v, 'f', decimals, 64))
}

// formatOptionalDecimalCommas formats v like .NET's "#,0.#" (up to 1 decimal, trailing .0 omitted).
func formatOptionalDecimalCommas(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	rounded := roundAwayFromZero(v, 1)
	s := strconv.FormatFloat(rounded, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return insertCommas(s)
}

// formatMaxDecimals formats v with up to maxDecimals fractional digits and no trailing zeros
// or thousands separators (matching .NET "0.###" or "0.#####").
func formatMaxDecimals(v float64, maxDecimals int) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	rounded := roundAwayFromZero(v, maxDecimals)
	s := strconv.FormatFloat(rounded, 'f', maxDecimals, 64)
	if strings.ContainsRune(s, '.') {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// formatCoordFloat formats a float64 coordinate without scientific notation, folding -0.0 to 0.
func formatCoordFloat(v float64) string {
	return strconv.FormatFloat(v+0.0, 'f', -1, 64)
}

func insertCommas(s string) string {
	neg := false
	if len(s) > 0 && s[0] == '-' {
		neg = true
		s = s[1:]
	}
	intPart := s
	fracPart := ""
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		intPart = s[:dot]
		fracPart = s[dot:]
	}
	n := len(intPart)
	if n <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	commas := (n - 1) / 3
	var buf strings.Builder
	buf.Grow(len(s) + commas + 1)
	if neg {
		buf.WriteByte('-')
	}
	lead := n % 3
	if lead == 0 {
		lead = 3
	}
	buf.WriteString(intPart[:lead])
	for i := lead; i < n; i += 3 {
		buf.WriteByte(',')
		buf.WriteString(intPart[i : i+3])
	}
	buf.WriteString(fracPart)
	return buf.String()
}
