package acceptenc

import (
	"slices"
	"testing"
)

func TestAllowedKeepsTheServersOrderAndHonoursQ(t *testing.T) {
	names := []string{"br", "zstd", "gzip"}
	for _, c := range []struct {
		header string
		want   []string
	}{
		{"", nil},
		{"gzip, deflate, br, zstd", []string{"br", "zstd", "gzip"}},
		{"gzip;q=1.0, br;q=0", []string{"gzip"}},
		{"GZIP; q=0.5, BR ;q=0.000", []string{"gzip"}},
		{"*", []string{"br", "zstd", "gzip"}},
		{"*;q=0, gzip", []string{"gzip"}},
		{"br;q=0, *", []string{"zstd", "gzip"}},
		{"identity", nil},
	} {
		if got := Allowed(c.header, names); !slices.Equal(got, c.want) {
			t.Errorf("Allowed(%q) = %v, want %v", c.header, got, c.want)
		}
	}
}
