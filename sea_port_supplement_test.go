package traderouter

import (
	"encoding/json"
	"strings"
	"testing"
)

func b4SeaPortSupLoadEntries(t *testing.T) []functionSupplementEntry {
	t.Helper()
	data, err := readEmbeddedBytes("unlocode-seaport-supplement.json")
	if err != nil {
		t.Fatalf("Sea-port supplement is not embedded: %v", err)
	}
	var entries []functionSupplementEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("failed to parse unlocode-seaport-supplement.json: %v", err)
	}
	return entries
}

func TestSeaPortSupplement_Entries_AreUniqueSourcedAndNameTheirCode(t *testing.T) {
	entries := b4SeaPortSupLoadEntries(t)
	if len(entries) != 14 {
		t.Fatalf("len(entries) = %d, want 14", len(entries))
	}

	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, dup := seen[entry.Code]; dup {
			t.Fatalf("duplicate sea-port supplement code %q", entry.Code)
		}
		seen[entry.Code] = struct{}{}

		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s must be a UN/LOCODE", entry.Code)
		}
		if record.Name != entry.Name {
			t.Fatalf("%s must name its UN/LOCODE record: got %q, want %q", entry.Code, entry.Name, record.Name)
		}
		if strings.TrimSpace(entry.Source) == "" {
			t.Fatalf("%s must cite a source", entry.Code)
		}
	}
}

func TestSeaPortSupplement_Entries_AddOnlyTheSeaPortFunctionWhereUnecePublishesNone(t *testing.T) {
	published, err := loadRawUnLocodeFunctions()
	if err != nil {
		t.Fatalf("loadRawUnLocodeFunctions failed: %v", err)
	}
	unLocodes, err := DefaultEngine().UnLocodes()
	if err != nil {
		t.Fatalf("DefaultEngine().UnLocodes() failed: %v", err)
	}

	for _, entry := range b4SeaPortSupLoadEntries(t) {
		original, ok := published[strings.ToUpper(entry.Code)]
		if !ok {
			t.Fatalf("%s not found in published unlocode.json.gz", entry.Code)
		}
		if original&FuncSeaPort != FuncNone {
			t.Fatalf("%s is supplemented only because UNECE records no sea-port function, got functions %v", entry.Code, original)
		}
		record := unLocodes.GetByCode(entry.Code)
		if record == nil {
			t.Fatalf("%s missing from UnLocodes", entry.Code)
		}
		want := original | FuncSeaPort
		if record.Functions != want {
			t.Fatalf("%s must keep its published functions: got %v, want %v", entry.Code, record.Functions, want)
		}
	}
}
