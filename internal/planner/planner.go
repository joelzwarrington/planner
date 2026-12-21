// Package planner loads, changes and saves the user's tasks and calendar events.
// It's shared by planner's user interfaces.
package planner

import "slices"

// Remove returns the items that aren't at any of the indexes.
func Remove[T any](items []T, indexes []int) []T {
	var kept []T
	for i, item := range items {
		if !slices.Contains(indexes, i) {
			kept = append(kept, item)
		}
	}
	return kept
}
