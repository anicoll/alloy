package nativeshadow

import (
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
)

// Scheduling perturbation: when ALLOY_PERTURB_SEED is set to a non-zero
// integer, tracker calls yield the processor at pseudo-random points. This
// widens the set of interleavings a run explores without adding any
// synchronization (it yields after releasing the tracker lock). Perturbation
// is an observer effect by design and is off unless requested.
var (
	perturbSeed    = parsePerturbSeed()
	perturbCounter atomic.Uint64
)

func parsePerturbSeed() uint64 {
	n, _ := strconv.ParseUint(os.Getenv("ALLOY_PERTURB_SEED"), 10, 64)
	return n
}

// perturb yields at roughly one in three tracker calls.
func (tr *Tracker) perturb() {
	if perturbSeed == 0 {
		return
	}
	x := perturbSeed + perturbCounter.Add(1)*0x9e3779b97f4a7c15
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	if x%3 == 0 {
		runtime.Gosched()
	}
}
