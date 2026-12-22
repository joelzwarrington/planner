package planner

import (
	"slices"
	"testing"
)

func TestCountNames(t *testing.T) {
	got := CountNames([][]string{{"b", "c", "b"}, nil, {"c"}, {"a"}})
	if want := []NameCount{{"c", 2}, {"a", 1}, {"b", 1}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
