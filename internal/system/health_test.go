package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadThermalLevelsAndMissingFile(t *testing.T) {
	dir := t.TempDir()

	// Missing file (e.g. macOS) must return Available=false cleanly.
	if st := ReadThermal(filepath.Join(dir, "missing")); st.Available {
		t.Fatalf("expected Available=false for missing path, got %+v", st)
	}

	cases := []struct {
		raw       string
		wantTemp  float64
		wantLevel string
	}{
		{"54200\n", 54.2, "ok"},
		{"76500\n", 76.5, "warn"},
		{"83100\n", 83.1, "critical"},
	}
	for _, tc := range cases {
		p := filepath.Join(dir, "temp")
		if err := os.WriteFile(p, []byte(tc.raw), 0o644); err != nil {
			t.Fatalf("write temp fixture: %v", err)
		}
		got := ReadThermal(p)
		if !got.Available || got.TempC != tc.wantTemp || got.Level != tc.wantLevel {
			t.Fatalf("raw=%q: got %+v, want temp=%.1f level=%s", tc.raw, got, tc.wantTemp, tc.wantLevel)
		}
	}
}
