package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework UIKit
void tikoWatchIsland(void);
*/
import "C"

var islandMoved func(islandSide)

// watchIsland calls fn with the side the island is on, now and as the screen
// turns.
func watchIsland(fn func(islandSide)) {
	islandMoved = fn
	C.tikoWatchIsland()
}

//export tikoIslandMoved
func tikoIslandMoved(side C.int) { islandMoved(islandSide(side)) }
