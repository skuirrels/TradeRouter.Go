package traderouter

import "strings"

// loadRawUnLocodeFunctions returns the functions UNECE publishes, before any supplement is applied.
func loadRawUnLocodeFunctions() (map[string]LocationFunctions, error) {
	result := make(map[string]LocationFunctions)
	err := scanUnLocodes(func(row rawUnLocode) { result[strings.ToUpper(row.code)] = row.functions })
	return result, err
}
