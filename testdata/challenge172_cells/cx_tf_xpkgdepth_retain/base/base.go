// Package base holds the record and the harmless method.
package base

// Rec is the record that app builds.
type Rec struct {
	N   int
	Kid *Rec
}

// Quiet only reads what it is given.
type Quiet struct{}

// Touch reads rs.
func (Quiet) Touch(rs []Rec) int {
	t := 0
	for i := range rs {
		t += rs[i].N
		if rs[i].Kid != nil {
			t += 1000 * rs[i].Kid.N
		}
	}
	return t
}
