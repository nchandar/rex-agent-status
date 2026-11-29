//go:build race

package ui

// raceSlowdown widens the render budget under -race, which makes every
// allocation and regex pass several times slower.
const raceSlowdown = 10
