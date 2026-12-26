package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Runs every example that needs no external service.
func TestSample_RunsOffline(t *testing.T) {
	for _, name := range []string{"TRADEROUTER_OSRM_URL", "TRADEROUTER_GOOGLE_MAPS_API_KEY"} {
		t.Setenv(name, "")
	}
	out, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = stdout }()

	main()

	text, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 18; i++ {
		if !strings.Contains(string(text), fmt.Sprintf("\n%d. ", i)) {
			t.Errorf("example %d printed nothing", i)
		}
	}
}
