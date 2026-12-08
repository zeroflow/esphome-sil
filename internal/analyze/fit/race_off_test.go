//go:build !race

package fit

// raceOn is true in a -race build: the slowest recovery tests skip there (make check would near its timeout).
const raceOn = false
