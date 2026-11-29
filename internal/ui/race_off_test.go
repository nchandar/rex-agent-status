//go:build !race

package ui

// raceSlowdown is 1 without -race: the budget is the real frame time.
const raceSlowdown = 1
