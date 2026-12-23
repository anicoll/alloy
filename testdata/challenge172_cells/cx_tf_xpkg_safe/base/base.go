// Package base is the sink that app writes to.
package base

// Quiet only reads what it is given.
type Quiet struct{}

// Put adds up v.
func (Quiet) Put(v []byte) int {
	t := 0
	for _, x := range v {
		t += int(x)
	}
	return t
}

// Sink has no Put of its own.
type Sink struct{ Quiet }
