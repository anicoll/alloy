// Package base holds the record and the harmless method.
package base

// Rec is the record that app builds.
type Rec struct {
	N   int
	Kid *Rec
}

// Quiet only reads what it is given.
type Quiet struct{}

// Touch reads r.
func (Quiet) Touch(r *Rec) int {
	if r.Kid != nil {
		return r.N + 1000*r.Kid.N
	}
	return r.N
}
